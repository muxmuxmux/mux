package api

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"most/core/directory"
	"most/core/store"
)

type liveSearchProbe struct {
	directory.Target
	started chan context.Context
}

func (p liveSearchProbe) Network() string        { return "whatsapp" }
func (p liveSearchProbe) AccountID() string      { return "whatsapp:fixture" }
func (p liveSearchProbe) CanSearch() bool        { return true }
func (p liveSearchProbe) CanResolve(string) bool { return false }

func (p liveSearchProbe) Search(ctx context.Context, _ string) ([]directory.Entry, error) {
	select {
	case p.started <- ctx:
		<-ctx.Done()
	case <-ctx.Done():
	}
	return nil, ctx.Err()
}

func reservedSearchID(t *testing.T, c *Core) string {
	t.Helper()
	var reply struct {
		ID string `json:"search_id"`
	}
	if err := json.Unmarshal(call(t, c, "search.reserve", nil), &reply); err != nil || reply.ID == "" {
		t.Fatalf("reserve: %+v, %v", reply, err)
	}
	return reply.ID
}

func TestOwnedSearchCancelBeforeDispatch(t *testing.T) {
	c, _ := newBareCore(t)
	id := reservedSearchID(t, c)
	call(t, c, "search.cancel", map[string]string{"search_id": id})
	if _, err := c.searchQuery(searchQueryParams{SearchID: id, Scope: "hub", Query: "Alice", Live: true}); !errors.Is(err, context.Canceled) {
		t.Fatalf("dispatch of canceled reservation: %v", err)
	}
	next := reservedSearchID(t, c)
	var res SearchResponse
	if err := json.Unmarshal(call(t, c, "search.query", map[string]any{
		"search_id": next, "scope": "hub", "query": "Bob", "live": true,
	}), &res); err != nil || res.SearchID != next {
		t.Fatalf("next query did not use its reserved ID: %+v, %v", res, err)
	}
	if _, err := c.searchQuery(searchQueryParams{SearchID: next, Scope: "hub", Query: "Bob", Live: true}); !errors.Is(err, context.Canceled) {
		t.Fatalf("second dispatch of the same reservation: %v", err)
	}
}

func TestOwnedSearchCannotStartLateOrCancelCurrentLiveWork(t *testing.T) {
	c, _ := newBareCore(t)
	a := reservedSearchID(t, c)
	old, err := c.beginOwnedSearch(a)
	if err != nil {
		t.Fatal(err)
	}
	// Hold A after admission, just before the shared live start boundary.
	call(t, c, "search.cancel", map[string]string{"search_id": a})
	if !errors.Is(old.ctx.Err(), context.Canceled) {
		t.Fatalf("A's local context remains active: %v", old.ctx.Err())
	}

	probe := liveSearchProbe{started: make(chan context.Context, 1)}
	if err := c.Store.UpsertAccount(t.Context(), &store.Account{ID: probe.AccountID(), Network: probe.Network(), Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	b := reservedSearchID(t, c)
	current, err := c.beginOwnedSearch(b)
	if err != nil {
		t.Fatal(err)
	}
	if pending, err := c.launchLiveSearch(current.ctx, current, b, "Bob", []directory.Target{probe}, nil, false); err != nil || len(pending) != 1 {
		t.Fatalf("B live start: %+v, %v", pending, err)
	}
	var running context.Context
	select {
	case running = <-probe.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the synthetic B target did not start")
	}

	// An abandoned reservation has no effect on an already-current request.
	reservedSearchID(t, c)
	call(t, c, "search.cancel", map[string]string{"search_id": a})
	if pending, err := c.launchLiveSearch(old.ctx, old, a, "Alice", []directory.Target{probe}, nil, true); !errors.Is(err, context.Canceled) || len(pending) != 0 {
		t.Fatalf("late A live start: %+v, %v", pending, err)
	}
	if err := running.Err(); err != nil {
		t.Fatalf("B provider work was canceled by A or a reservation: %v", err)
	}
	call(t, c, "search.cancel", map[string]string{"search_id": b})
	select {
	case <-running.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("explicit cancellation did not reach B's fake provider")
	}
}
