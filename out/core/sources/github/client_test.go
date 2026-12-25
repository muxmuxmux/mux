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

// GraphQL says a rate limit in a 200 answer. It lasts until that answer's reset when nothing
// remains, and otherwise one minute, doubling on each repeat until a query is answered.
func TestGraphQLRateLimitInASuccessfulAnswer(t *testing.T) {
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	reset := now.Add(25 * time.Minute)
	remaining, limited := "0", true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Resource", ResourceGraphQL)
		w.Header().Set("X-RateLimit-Remaining", remaining)
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
		if !limited {
			_, _ = w.Write([]byte(`{"data":{}}`))
			return
		}
		_, _ = w.Write([]byte(`{"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded"}]}`))
	}))
	defer srv.Close()
	c := NewClient(srv.URL, token)
	c.Now = func() time.Time { return now }
	until := func() time.Duration {
		t.Helper()
		var rl *RateLimitError
		if err := c.GraphQL(ctx, "query { viewer { login } }", nil, nil); !errors.As(err, &rl) {
			t.Fatalf("answer = %v, want a rate limit", err)
		}
		d := rl.Until.Sub(now)
		now = rl.Until.Add(time.Second)
		return d
	}
	if d := until(); d != 25*time.Minute {
		t.Fatalf("limited for %v, want until the answer's reset", d)
	}
	remaining = "4000"
	for _, want := range []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute} {
		if d := until(); d != want {
			t.Fatalf("limited for %v, want %v", d, want)
		}
	}
	limited = false
	if err := c.GraphQL(ctx, "query { viewer { login } }", nil, nil); err != nil {
		t.Fatal(err)
	}
	limited = true
	if d := until(); d != time.Minute {
		t.Fatalf("limited for %v after an answered query, want a minute", d)
	}
}

// A sign-in survives an answer lost while the user approves the code: the token is asked for again
// at the next interval. A refusal ends it.
func TestDeviceSignInOutlivesALostAnswer(t *testing.T) {
	ctx := context.Background()
	answers := []func(http.ResponseWriter){
		func(w http.ResponseWriter) { w.WriteHeader(http.StatusBadGateway) },
		func(http.ResponseWriter) { panic(http.ErrAbortHandler) },
		func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{"error":"authorization_pending"}`)) },
		func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{"access_token":"gho_example"}`)) },
	}
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n++
		answers[n-1](w)
	}))
	defer srv.Close()
	if tok, err := PollDeviceToken(ctx, srv.URL, "client", &DeviceCode{DeviceCode: "dev-123"}); err != nil || tok != "gho_example" || n != 4 {
		t.Fatalf("token %q after %d requests, %v", tok, n, err)
	}
	refused := httptest.NewServer(http.NotFoundHandler())
	defer refused.Close()
	if _, err := PollDeviceToken(ctx, refused.URL, "client", &DeviceCode{DeviceCode: "dev-123"}); err == nil || err.Error() != "GitHub answered 404" {
		t.Fatalf("a refusal = %v", err)
	}
}
