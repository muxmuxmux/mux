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
	draftTestDelay = 200 * time.Millisecond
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
	draftTestDelay = time.Hour // the replacing schedule never comes due by itself
	go func() {
		c.scheduleDraft("draft", func() { replaced.Add(1) })
		close(replacementSet)
	}()
	time.Sleep(400 * time.Millisecond)
	d.mu.Unlock()
	wait("the first export", firstRan)
	wait("the replacing schedule", replacementSet)
	d.mu.Lock()
	replacement := d.timers["draft"]
	d.mu.Unlock()
	if replacement == nil {
		t.Fatal("the replacing schedule is not tracked, so a later change cannot postpone it")
	}

	// Typing continues: this schedule replaces the previous one, which must not run.
	draftTestDelay = 10 * time.Millisecond
	c.scheduleDraft("draft", func() { close(lastRan) })
	wait("the last export", lastRan)
	if n := replaced.Load(); n != 0 || replacement.Stop() {
		t.Fatalf("a replaced schedule was left running, and ran %d time(s)", n)
	}
	d.mu.Lock()
	left := len(d.timers)
	d.mu.Unlock()
	if left != 0 {
		t.Fatalf("%d timer(s) left tracked after the last export", left)
	}
}
