package api

import (
	"encoding/json"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestTimerTickBacksOffOverdueExactWakeDuringStartup(t *testing.T) {
	dataDir := t.TempDir()
	// Core sets process-wide paths. Restore them before the test directory is removed.
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	clock := newTestClock(time.Date(2031, 3, 4, 2, 0, 0, 0, time.UTC))
	onReady := make(chan struct{})
	startLoop := make(chan struct{})
	var fired atomic.Int32
	c, err := New(Config{
		DataDir: dataDir, LogLevel: "warn", Networks: []string{"none"}, Now: clock.Now, Location: time.UTC,
		OnEvent: func(data []byte) {
			var event struct{ Type string }
			if json.Unmarshal(data, &event) == nil {
				switch event.Type {
				case "core.ready":
					close(onReady)
					<-startLoop // Keep timer delivery under manual control.
				case "reminder.fired":
					fired.Add(1)
				}
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)
	t.Cleanup(func() { close(startLoop) })
	select {
	case <-onReady:
	case <-time.After(30 * time.Second):
		t.Fatal("core did not become ready")
	}
	setReady := func(ready bool) {
		c.mu.Lock()
		c.ready = ready
		c.mu.Unlock()
	}
	nextAlarm := func(method string, due int64, pending bool) {
		t.Helper()
		var result struct {
			Due     int64 `json:"due_ts"`
			Exact   bool  `json:"exact"`
			Pending *bool `json:"startup_pending"`
		}
		if err := json.Unmarshal(call(t, c, method, nil), &result); err != nil {
			t.Fatal(err)
		}
		if result.Due != due || !result.Exact {
			t.Fatalf("%s: due = %d, exact = %v; want %d, exact", method, result.Due, result.Exact, due)
		}
		if pending && (result.Pending == nil || !*result.Pending) || !pending && result.Pending != nil {
			t.Fatalf("%s: want startup_pending only if %v", method, pending)
		}
	}
	g1 := groupConversation(t, c, "!one:most.local", "Fords")
	g2 := groupConversation(t, c, "!two:most.local", "Climbing")
	due := clock.Now().Add(time.Minute).UnixMilli()
	later := clock.Now().Add(time.Hour).UnixMilli()
	call(t, c, "reminder.set", map[string]any{"thread_id": fmt.Sprintf("c:%d", g1), "due_ts": due})
	call(t, c, "reminder.set", map[string]any{"thread_id": fmt.Sprintf("c:%d", g2), "due_ts": later})

	setReady(false)
	nextAlarm("timers.tick", due, false)
	clock.Advance(time.Minute)
	nextAlarm("timers.tick", due, true)
	nextAlarm("timers.tick", due, true)
	nextAlarm("timers.next", due, false)
	if count := fired.Load(); count != 0 {
		t.Fatalf("cold reminder notifications = %d, want 0", count)
	}

	setReady(true)
	nextAlarm("timers.tick", later, false)
	nextAlarm("timers.tick", later, false)
	if count := fired.Load(); count != 1 {
		t.Fatalf("ready reminder notifications = %d, want 1", count)
	}
}

// TestPollsNeverSetTheExactWake (architecture.md "Timers and wake-ups"): with only background
// polls due and the app hidden, the core asks for no exact wake-up within the next hour; the polls
// stay on its own timer loop. A snooze is due work and does set it.
func TestPollsNeverSetTheExactWake(t *testing.T) {
	clock := newTestClock(time.Date(2031, 3, 4, 2, 0, 0, 0, time.UTC)) // overnight
	c, _ := newBareCoreWith(t, clock.Now, time.UTC)
	call(t, c, "app.visible", map[string]bool{"visible": false})
	now := clock.Now()
	poll := now.Add(time.Minute).UnixMilli()
	c.requests.mu.Lock()
	c.requests.next = map[string]time.Time{"discord:1": time.UnixMilli(poll)}
	c.requests.mu.Unlock()

	nextExact := func() int64 {
		var next struct {
			DueTS int64 `json:"due_ts"`
		}
		_ = json.Unmarshal(call(t, c, "timers.next", nil), &next)
		return next.DueTS
	}
	if due := nextExact(); due != 0 && due < now.Add(time.Hour).UnixMilli() {
		t.Fatalf("an exact wake-up at %v for polls only", time.UnixMilli(due).Sub(now))
	}
	if loop, err := c.nextLoopDue(); err != nil || loop != poll {
		t.Fatalf("loop due = %d, %v; want the poll at %d", loop, err, poll)
	}

	g := groupConversation(t, c, "!g:most.local", "Fords")
	snooze := now.Add(2 * time.Hour).UnixMilli()
	call(t, c, "reminder.set", map[string]any{"thread_id": fmt.Sprintf("c:%d", g), "due_ts": snooze})
	if due := nextExact(); due != snooze {
		t.Fatalf("exact wake-up = %d, want the snooze at %d", due, snooze)
	}
}

func TestEarliestDueSkipsPolls(t *testing.T) {
	dues := []timerDue{
		{"github", 100, false},
		{"requests", 50, false},
		{"snooze", 0, true},
		{"send_later", 300, true},
		{"keepalive", 200, true},
	}
	if due, owner := earliestDue(dues, true); due != 200 || owner != "keepalive" {
		t.Fatalf("exact = %d %s", due, owner)
	}
	if due, owner := earliestDue(dues, false); due != 50 || owner != "requests" {
		t.Fatalf("any = %d %s", due, owner)
	}
	if due, owner := earliestDue(dues[:2], true); due != 0 || owner != "" {
		t.Fatalf("polls only = %d %s", due, owner)
	}
}
