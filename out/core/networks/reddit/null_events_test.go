package reddit

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"maunium.net/go/mautrix/event"
)

// TestNullEventsAreSkipped has the homeserver send null in place of an event, in a sync and in a
// page of history: the nulls are left out and the messages beside them arrive.
func TestNullEventsAreSkipped(t *testing.T) {
	ctx := context.Background()
	e := startEnv(t)
	ul, err := e.login(t, map[string]string{FieldSession: "good", FieldLoid: "l1"})
	if err != nil {
		t.Fatal(err)
	}
	dm := e.conversation(t, dmRoom, "alice_r")
	e.fake.locked(func() {
		e.fake.pending = append(e.fake.pending, map[string]any{dmRoom: map[string]any{
			"timeline":  map[string]any{"events": []any{nil, message("$n1", alice, "beside a null", time.Now().UnixMilli(), nil)}},
			"ephemeral": map[string]any{"events": []any{nil}},
		}})
	})
	waitFor(t, "the message beside a null", func() bool {
		items, _ := e.st.ListItems(ctx, dm.ID, 0, 10)
		for _, it := range items {
			if it.Summary == "beside a null" {
				return true
			}
		}
		return false
	})

	raw, err := json.Marshal([]any{nil, message("$n0", alice, "older", 1, nil), nil})
	if err != nil {
		t.Fatal(err)
	}
	var page []*event.Event
	if err = json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	c := ul.Client.(*RedditClient)
	portal, err := e.br.GetExistingPortalByKey(ctx, c.portalKey(dmRoom))
	if err != nil || portal == nil {
		t.Fatal("no DM portal", err)
	}
	if got := c.backfillMessages(ctx, portal, dmRoom, page, time.Time{}); len(got) != 1 {
		t.Fatalf("backfilled %d messages from a page with nulls, want 1", len(got))
	}
}
