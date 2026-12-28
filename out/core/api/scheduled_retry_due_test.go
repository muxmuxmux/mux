package api

import (
	"errors"
	"sync"
	"testing"
	"time"

	"most/core/store"
)

// TestScheduledFreshDueDuringRetryWait: a message that comes due while another one waits for its
// retry is sent at its own time, and the waiting one is not tried before its retry time
// (outbound.md "Send later": tried again every minute).
func TestScheduledFreshDueDuringRetryWait(t *testing.T) {
	clock := restartClock()
	var mu sync.Mutex
	tries := map[string]int{}
	send := func(_ int64, text, _ string) (*store.Item, error) {
		mu.Lock()
		defer mu.Unlock()
		tries[text]++
		if text == "retry me" {
			return nil, errors.New("not connected")
		}
		return nil, nil
	}
	tried := func(text string) int {
		mu.Lock()
		defer mu.Unlock()
		return tries[text]
	}
	c := openCore(t, t.TempDir(), clock, send)
	defer c.Shutdown()
	ctx := c.ctx
	_ = c.Store.UpsertAccount(ctx, &store.Account{ID: "whatsapp:1", Kind: "chat", Network: "whatsapp"})
	convID, _, err := c.Store.EnsureConversation(ctx, "!scheduled-retry-wait", "whatsapp:1", "dm")
	if err != nil {
		t.Fatal(err)
	}
	start := clock.Now()
	at := func(d time.Duration) int64 { return start.Add(d).UnixMilli() }
	if _, err = c.scheduleAdd(convID, "retry me", "", "", at(-time.Second)); err != nil {
		t.Fatal(err)
	}
	// The timer loop may run the queue too; a run waits for the one before it, so after this the
	// first message was tried exactly once.
	c.runScheduled("test")
	if n := tried("retry me"); n != 1 {
		t.Fatalf("the failing message was tried %d times, want 1", n)
	}
	fresh, err := c.scheduleAdd(convID, "fresh", "", "", at(10*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if next := c.nextScheduledDue(); next != at(10*time.Second) {
		t.Fatalf("next due %d ms after the start, want the fresh message's 10000", next-at(0))
	}

	clock.Advance(10 * time.Second)
	c.runScheduled("test")
	if got, _ := c.Store.GetScheduled(ctx, fresh.ID); got == nil || got.Status != "sent" {
		t.Fatalf("the fresh message at its time: %+v", got)
	}
	if n := tried("retry me"); n != 1 {
		t.Fatalf("the waiting message was tried %d times before its retry time, want 1", n)
	}
	if next := c.nextScheduledDue(); next != at(retryDelay) {
		t.Fatalf("next due %d ms after the start, want the retry's %d", next-at(0), retryDelay.Milliseconds())
	}

	clock.Advance(retryDelay - 10*time.Second)
	c.runScheduled("test")
	if n := tried("retry me"); n != 2 {
		t.Fatalf("the waiting message was tried %d times at its retry time, want 2", n)
	}
}

// TestScheduledNewFailureKeepsTheRetryTime: a message that fails while another one waits for its
// retry does not put that retry off (outbound.md "Send later").
func TestScheduledNewFailureKeepsTheRetryTime(t *testing.T) {
	clock := restartClock()
	var mu sync.Mutex
	tries := map[string]int{}
	c := openCore(t, t.TempDir(), clock, func(_ int64, text, _ string) (*store.Item, error) {
		mu.Lock()
		defer mu.Unlock()
		tries[text]++
		return nil, errors.New("not connected")
	})
	defer c.Shutdown()
	_ = c.Store.UpsertAccount(c.ctx, &store.Account{ID: "whatsapp:1", Kind: "chat", Network: "whatsapp"})
	convID, _, err := c.Store.EnsureConversation(c.ctx, "!scheduled-two-failures", "whatsapp:1", "dm")
	if err != nil {
		t.Fatal(err)
	}
	start := clock.Now()
	run := func(want map[string]int) {
		t.Helper()
		c.runScheduled("test")
		mu.Lock()
		defer mu.Unlock()
		for text, n := range want {
			if tries[text] != n {
				t.Fatalf("%q was tried %d times %v after the start, want %d", text, tries[text], clock.Now().Sub(start), n)
			}
		}
	}
	add := func(text string, due time.Time) {
		t.Helper()
		if _, err := c.scheduleAdd(convID, text, "", "", due.UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	add("first", start.Add(-time.Second))
	run(map[string]int{"first": 1})
	add("second", start.Add(retryDelay-10*time.Second))
	clock.Advance(retryDelay - 10*time.Second)
	run(map[string]int{"first": 1, "second": 1})
	if next := c.nextScheduledDue(); next != start.Add(retryDelay).UnixMilli() {
		t.Fatalf("next due %d ms after the start, want the first message's retry", next-start.UnixMilli())
	}
	clock.Advance(10 * time.Second)
	run(map[string]int{"first": 2, "second": 2})
	clock.Advance(retryDelay - time.Second)
	run(map[string]int{"first": 2, "second": 2})
}
