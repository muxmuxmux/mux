package api

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// A schedule that replaces one whose timer has already fired stays tracked, so the next change
// still postpones it: a draft is exported once after typing stops, not while it continues.
func TestScheduleDraftTracksReplacementOfFiredTimer(t *testing.T) {
	draftTestDelay = 300 * time.Millisecond
	t.Cleanup(func() { draftTestDelay = 0 })
	c := &Core{ctx: context.Background()}
	d := &c.emailDrafts
	wait := func(what string, done <-chan struct{}) {
		t.Helper()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatalf("timed out: %s", what)
		}
	}
	var replaced atomic.Int32
	firstRan, replacementSet, lastRan := make(chan struct{}), make(chan struct{}), make(chan struct{})

	c.scheduleDraft("draft", func() { close(firstRan) })
	// Hold the schedule lock past the first timer, so its callback and the replacing schedule
	// both wait for it, the schedule first.
	d.mu.Lock()
	go func() {
		c.scheduleDraft("draft", func() { replaced.Add(1) })
		close(replacementSet)
	}()
	time.Sleep(450 * time.Millisecond)
	d.mu.Unlock()
	wait("the first export", firstRan)
	wait("the replacing schedule", replacementSet)

	// Typing continues: this schedule replaces the previous one, which must not run.
	c.scheduleDraft("draft", func() { close(lastRan) })
	wait("the last export", lastRan)
	time.Sleep(100 * time.Millisecond)
	if n := replaced.Load(); n != 0 {
		t.Fatalf("a replaced schedule still ran %d time(s)", n)
	}
	d.mu.Lock()
	left := len(d.timers)
	d.mu.Unlock()
	if left != 0 {
		t.Fatalf("%d timer(s) left tracked after the last export", left)
	}
}
