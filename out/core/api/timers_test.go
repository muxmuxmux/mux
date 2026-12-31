package api

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type alarmTestEvent struct {
	Type  string
	Due   int64 `json:"due_ts"`
	Exact bool
}

func newManualAlarmCore(t *testing.T, now func() time.Time, collect func(alarmTestEvent)) *Core {
	t.Helper()
	dataDir := t.TempDir()
	// Core sets process-wide paths. Restore them before the test directory is removed.
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	onReady := make(chan struct{})
	startLoop := make(chan struct{})
	c, err := New(Config{
		DataDir: dataDir, LogLevel: "warn", Networks: []string{"none"}, Now: now, Location: time.UTC,
		OnEvent: func(data []byte) {
			var event alarmTestEvent
			if json.Unmarshal(data, &event) != nil {
				return
			}
			if event.Type == "core.ready" {
				close(onReady)
				// Startup publishes an initial alarm and starts the live timer loop after this event.
				<-startLoop
				return
			}
			collect(event)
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
	return c
}

func TestTimerTickBacksOffOverdueExactWakeDuringStartup(t *testing.T) {
	clock := newTestClock(time.Date(2031, 3, 4, 2, 0, 0, 0, time.UTC))
	var fired atomic.Int32
	c := newManualAlarmCore(t, clock.Now, func(e alarmTestEvent) {
		if e.Type == "reminder.fired" {
			fired.Add(1)
		}
	})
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

// An exact schedule still overdue after a tick ran it does not ask for an alarm in the past, which
// would fire at once and again (battery.md "Alarms on Android"). A trigger that drops the fired mark
// keeps the snooze due.
func TestTimerTickPausesTheAlarmForAnOverdueSchedule(t *testing.T) {
	clock := newTestClock(time.Date(2031, 3, 4, 2, 0, 0, 0, time.UTC))
	var alarmMu sync.Mutex
	var alarms []alarmTestEvent
	c := newManualAlarmCore(t, clock.Now, func(e alarmTestEvent) {
		if e.Type == "timers.next" {
			alarmMu.Lock()
			alarms = append(alarms, e)
			alarmMu.Unlock()
		}
	})
	if _, err := c.Store.DB.ExecContext(c.ctx, `CREATE TRIGGER test_snooze_stays_due AFTER UPDATE OF fired_ts ON most_reminder
		BEGIN UPDATE most_reminder SET fired_ts = NULL WHERE thread_key = NEW.thread_key; END`); err != nil {
		t.Fatal(err)
	}
	g := groupConversation(t, c, "!one:most.local", "Fords")
	call(t, c, "reminder.set", map[string]any{"thread_id": fmt.Sprintf("c:%d", g), "due_ts": clock.Now().Add(time.Minute).UnixMilli()})
	clock.Advance(2 * time.Minute)
	alarm := func(method string) {
		t.Helper()
		var next struct {
			Due   int64 `json:"due_ts"`
			Exact bool  `json:"exact"`
		}
		if err := json.Unmarshal(call(t, c, method, nil), &next); err != nil || !next.Exact {
			t.Fatalf("%s: next alarm: %+v, %v", method, next, err)
		}
		if wait := time.UnixMilli(next.Due).Sub(clock.Now()); wait != overdueAlarmPause {
			t.Fatalf("%s: the next alarm is in %v, want %v", method, wait, overdueAlarmPause)
		}
	}
	alarm("timers.tick")
	// The pass itself tells the platform its next alarm too, and that one must not undo the pause.
	alarmMu.Lock()
	before := len(alarms)
	alarmMu.Unlock()
	alarm("timers.tick")
	alarm("timers.next")
	alarmMu.Lock()
	defer alarmMu.Unlock()
	if len(alarms) == before {
		t.Fatal("the pass told the platform no next alarm")
	}
	paused := clock.Now().Add(overdueAlarmPause).UnixMilli()
	for _, e := range alarms[before:] {
		if e.Due != paused || !e.Exact {
			t.Fatalf("the pass told the platform due = %d, exact = %v; want %d, exact", e.Due, e.Exact, paused)
		}
	}
	// Another schedule due before that keeps its time; a poll does not count.
	ms := clock.Now().UnixMilli()
	pass := alarmPass{ticked: ms, retry: ms + 60_000}
	dues := []timerDue{{"snooze", ms - 1000, true}, {"github", ms + 5_000, false}, {"send_later", ms + 20_000, true}}
	if due := pass.pastOverdue(dues); due != ms+20_000 {
		t.Fatalf("the next alarm is in %d ms, want 20 s", due-ms)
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
