package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"most/core/wakepolicy"
)

// graphFeedsHoldPolls makes the core's own timer passes hold polls, so only the test's passes
// decide whether a feed is fetched.
func graphFeedsHoldPolls(c *Core) {
	c.battery.mu.Lock()
	c.battery.cached = &wakepolicy.Decision{PollMode: wakepolicy.PollOnWake}
	c.battery.cachedAt = time.Now()
	c.battery.wakeUntil = time.Time{}
	c.battery.mu.Unlock()
}

// TestGraphFeedsWaitForAnAllowedPollPass (battery.md "Polls"): a timer pass that holds polls does
// not fetch the calendar feeds; the next pass that allows polls does.
func TestGraphFeedsWaitForAnAllowedPollPass(t *testing.T) {
	c, _ := newBareCore(t)
	graphFeedsHoldPolls(c)
	var hits atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		// A fetch that started stays in flight until the test has looked.
		<-release
		w.Header().Set("Content-Type", "text/calendar")
		_, _ = io.WriteString(w, "BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n")
	}))
	defer srv.Close()
	defer close(release)
	if err := c.graph.AddFeed(c.ctx, srv.URL+"/alice.ics"); err != nil {
		t.Fatal(err)
	}
	c.fireGraph(false)
	if c.graphFetching.Load() || hits.Load() != 0 {
		t.Fatal("a pass that holds polls fetched the calendar feeds")
	}
	c.fireGraph(true)
	waitUntil(t, func() bool { return hits.Load() == 1 })
}

// TestGraphFeedClientStaysOnTheFeedHost (graph.md "Events from email and calendar feeds"): a feed
// is fetched from its own host only, so a redirect within the host is followed and one to another
// host is refused before that host is contacted.
func TestGraphFeedClientStaysOnTheFeedHost(t *testing.T) {
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhere.Add(1)
		_, _ = io.WriteString(w, "BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n")
	}))
	defer other.Close()
	// The same listener under another host name.
	otherURL := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	if otherURL == other.URL {
		t.Fatalf("the test server is not on 127.0.0.1: %s", other.URL)
	}
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/moved.ics":
			http.Redirect(w, r, "/here.ics", http.StatusFound)
		case "/away.ics":
			http.Redirect(w, r, otherURL+"/alice.ics", http.StatusFound)
		default:
			_, _ = io.WriteString(w, "BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n")
		}
	}))
	defer feed.Close()
	client := graphFeedClient()
	resp, err := client.Get(feed.URL + "/moved.ics")
	if err != nil {
		t.Fatalf("a redirect within the feed's host: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Request.URL.Path != "/here.ics" {
		t.Fatalf("a redirect within the feed's host ended at %s with %s", resp.Request.URL.Path, resp.Status)
	}
	resp, err = client.Get(feed.URL + "/away.ics")
	if resp != nil {
		resp.Body.Close()
	}
	if err == nil || elsewhere.Load() != 0 {
		t.Fatalf("a redirect to another host: error %v, %d requests there", err, elsewhere.Load())
	}
}
