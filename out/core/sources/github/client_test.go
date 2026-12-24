package github

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

// A request in flight holds the client for the next request only: the rate-limit state, and the
// account's due time and foreground switch that read it, answer without waiting for the network.
func TestClientStateDoesNotWaitForARequest(t *testing.T) {
	var inFlight, most atomic.Int32
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n := inFlight.Add(1); n > most.Load() {
			most.Store(n)
		}
		defer inFlight.Add(-1)
		started <- struct{}{}
		<-release
		w.Header().Set("X-RateLimit-Remaining", "4000")
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()
	acc := New(Options{Login: "alice", Token: token, Store: openStore(t), Log: zerolog.Nop(), API: srv.URL})
	c := acc.client

	done := make(chan error, 2)
	get := func() {
		_, err := c.Do(context.Background(), Request{Path: "/user"})
		done <- err
	}
	go get()
	<-started
	go get()

	read := make(chan struct{})
	go func() {
		c.BlockedUntil()
		c.Low()
		c.Remaining()
		c.Scopes()
		acc.NextDue()
		acc.SetForeground(true)
		close(read)
	}()
	waited := false
	select {
	case <-read:
	case <-time.After(2 * time.Second):
		waited = true
	}
	// Long enough for the second request to reach the server, were it not held back.
	time.Sleep(50 * time.Millisecond)
	close(release)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if waited {
		t.Fatal("reading the client's state waited for the request in flight")
	}
	if most.Load() != 1 {
		t.Fatalf("%d requests ran at once; an account's requests run one at a time", most.Load())
	}
	if remaining, _ := c.Remaining(); remaining != 4000 {
		t.Fatalf("remaining = %d after the answers", remaining)
	}
}

// A rate limit with nothing remaining lasts until that answer's own reset (github.md "Rate
// limits"): a GraphQL window ends at its time, not at the REST window's.
func TestRateLimitLastsUntilTheAnswersReset(t *testing.T) {
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	restReset, graphQLReset := now.Add(50*time.Minute), now.Add(10*time.Minute)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/graphql" {
			w.Header().Set("X-RateLimit-Resource", ResourceGraphQL)
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(graphQLReset.Unix(), 10))
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"API rate limit exceeded"}`))
			return
		}
		w.Header().Set("X-RateLimit-Resource", ResourceREST)
		w.Header().Set("X-RateLimit-Remaining", "4000")
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(restReset.Unix(), 10))
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()
	c := NewClient(srv.URL, token)
	c.Now = func() time.Time { return now }
	if _, err := c.Do(ctx, Request{Path: "/user"}); err != nil {
		t.Fatal(err)
	}
	err := c.GraphQL(ctx, "query { viewer { login } }", nil, nil)
	var rl *RateLimitError
	if !errors.As(err, &rl) || !rl.Until.Equal(graphQLReset) {
		t.Fatalf("GraphQL rate limit = %v, want until %v", err, graphQLReset)
	}
	if got := c.BlockedUntil(); !got.Equal(graphQLReset) {
		t.Fatalf("blocked until %v, want %v", got, graphQLReset)
	}
}
