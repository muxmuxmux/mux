package api

import (
	"fmt"
	"testing"
	"time"
)

func TestCuratedOverduePause(t *testing.T) {
	for passes, want := range map[int]time.Duration{
		0: 0, 1: time.Second, 2: 2 * time.Second, 3: 4 * time.Second, 4: 8 * time.Second,
		5: reminderOverdueCap, 60: reminderOverdueCap,
	} {
		if got := reminderOverduePause(passes); got != want {
			t.Errorf("after %d overdue passes: pause %v, want %v", passes, got, want)
		}
	}
}

// The timer loop does not poll (architecture.md "Timers and wake-ups"). A schedule that is still
// due after its pass gets one immediate second pass, then pauses that grow, and it keeps being
// retried. A trigger that drops the fired mark keeps one snooze due however often it fires.
func TestCuratedTimerLoopPausesWhileAScheduleStaysOverdue(t *testing.T) {
	c, events := newBareCore(t)
	g := groupConversation(t, c, "!overdue:most.local", "Fords")
	thread := fmt.Sprintf("c:%d", g)
	if _, err := c.Store.DB.ExecContext(c.ctx, `CREATE TRIGGER test_snooze_stays_due AFTER UPDATE OF fired_ts ON most_reminder
		BEGIN UPDATE most_reminder SET fired_ts = NULL WHERE thread_key = NEW.thread_key; END`); err != nil {
		t.Fatal(err)
	}
	fired := func() int {
		n := 0
		for _, e := range events() {
			if e["type"] == "reminder.fired" && e["thread_id"] == thread {
				n++
			}
		}
		return n
	}
	due := time.Now().Add(100 * time.Millisecond)
	call(t, c, "reminder.set", map[string]any{"thread_id": thread, "due_ts": due.UnixMilli()})

	deadline := due.Add(10 * time.Second)
	for fired() < 1 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if fired() < 1 {
		t.Fatal("the schedule did not fire after its due time")
	}
	// The passes are bounded by the time measured after counting them, so a stalled test still
	// passes and a loop running back to back still fails: the pass, one immediate retry, and one
	// more for each pause that has ended. due_ts is in whole milliseconds, so the stored due time
	// is up to 1 ms before due.
	time.Sleep(time.Until(due.Add(600 * time.Millisecond)))
	seen := fired()
	elapsed := time.Since(due) + time.Millisecond
	allowed := 2
	for passes, boundary := 1, time.Duration(0); ; passes++ {
		boundary += reminderOverduePause(passes)
		if boundary > elapsed {
			break
		}
		allowed++
	}
	if seen > allowed {
		t.Fatalf("passes in the first %v after the due time = %d, want at most %d", elapsed, seen, allowed)
	}
	deadline = due.Add(15 * time.Second)
	for fired() < 3 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := fired(); n < 3 {
		t.Fatalf("an overdue schedule was not retried after the pause: %d passes", n)
	}
}
