package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"most/core/sources/devicecalendar"
	"most/core/store"
)

// Restart tests: a core stops, time passes while nothing runs, and a new core opens the same data
// directory. Whatever came due while it was off fires once at that start (views.md "Reminders and
// snooze", outbound.md "Send later on the device").

// restartClock starts two days in the past, so every due time the tests use already lies in the
// past on the real clock and the core's timer loop runs at once at start; the fake clock decides
// what is due.
func restartClock() *testClock {
	return newTestClock(time.Now().Add(-48 * time.Hour).Truncate(time.Minute))
}

type restartCore struct {
	*Core
	mu     sync.Mutex
	events []map[string]any
}

func (r *restartCore) Events() []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]map[string]any(nil), r.events...)
}

func (r *restartCore) count(pred func(map[string]any) bool) int {
	n := 0
	for _, e := range r.Events() {
		if pred(e) {
			n++
		}
	}
	return n
}

// waitFor waits until an event matching pred arrives.
func (r *restartCore) waitFor(t *testing.T, what string, pred func(map[string]any) bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if r.count(pred) > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %s event", what)
}

// openCore starts a core on dir with the clock (nil: the real one) and waits until it is ready. The
// caller stops it.
func openCore(t *testing.T, dir string, clock *testClock, send func(int64, string, string) (*store.Item, error)) *restartCore {
	t.Helper()
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	var now func() time.Time
	if clock != nil {
		now = clock.Now
	}
	r := &restartCore{}
	ready := make(chan struct{}, 1)
	// Set before the start, so no event of the start is missed.
	onEvent := func(data []byte) {
		var evt map[string]any
		_ = json.Unmarshal(data, &evt)
		r.mu.Lock()
		r.events = append(r.events, evt)
		r.mu.Unlock()
		if evt["type"] == "core.ready" {
			select {
			case ready <- struct{}{}:
			default:
			}
		}
	}
	c, err := New(Config{DataDir: dir, LogLevel: "warn", Networks: []string{"none"}, Now: now, SendScheduled: send, OnEvent: onEvent})
	if err != nil {
		t.Fatal(err)
	}
	r.Core = c
	select {
	case <-ready:
	case <-time.After(30 * time.Second):
		c.Shutdown()
		t.Fatal("core did not become ready")
	}
	return r
}

func isType(typ string) func(map[string]any) bool {
	return func(e map[string]any) bool { return e["type"] == typ }
}

// startScheduledDone matches the scheduled.changed event that ends startScheduled (it names no
// conversation).
func startScheduledDone(e map[string]any) bool {
	_, named := e["conversation_ids"]
	return e["type"] == "scheduled.changed" && !named
}

func hubThreads(t *testing.T, c *Core, params map[string]any) []store.Thread {
	t.Helper()
	var hub []store.Thread
	if err := json.Unmarshal(call(t, c, "hub.threads", params), &hub); err != nil {
		t.Fatal(err)
	}
	return hub
}

func findThread(hub []store.Thread, id string) *store.Thread {
	for i := range hub {
		if hub[i].ID == id {
			return &hub[i]
		}
	}
	return nil
}

// TestSnoozeAcrossRestart: a snooze that came due while the core was off fires once at the next
// start (a notification, and the row back on top with the Snoozed mark); a later start does not
// fire it again; Unsnooze and Clear made after a restart hold across the next one.
func TestSnoozeAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	clock := restartClock()

	c1 := openCore(t, dir, clock, nil)
	g1 := groupConversation(t, c1.Core, "!fords:most.local", "Fords")
	g2 := groupConversation(t, c1.Core, "!climbing:most.local", "Climbing")
	g3 := groupConversation(t, c1.Core, "!books:most.local", "Books")
	t1, t2 := fmt.Sprintf("c:%d", g1), fmt.Sprintf("c:%d", g2)
	due := clock.Now().Add(time.Hour).UnixMilli()
	call(t, c1.Core, "reminder.set", map[string]any{"thread_id": t1, "due_ts": due})
	call(t, c1.Core, "reminder.set", map[string]any{"thread_id": t2, "due_ts": clock.Now().Add(10 * time.Hour).UnixMilli()})
	if hub := hubThreads(t, c1.Core, map[string]any{}); len(hub) != 1 {
		t.Fatalf("snoozed threads in the hub: %+v", hub)
	}
	c1.Shutdown()

	// Three hours pass while the core is off.
	clock.Advance(3 * time.Hour)
	firedT1 := func(e map[string]any) bool { return e["type"] == "reminder.fired" && e["thread_id"] == t1 }
	c2 := openCore(t, dir, clock, nil)
	c2.waitFor(t, "reminder.fired", firedT1)
	if e := c2.Events(); len(e) > 0 {
		for _, ev := range e {
			if firedT1(ev) && ev["title"] != "Fords" {
				t.Fatalf("notification names %v", ev["title"])
			}
		}
	}
	call(t, c2.Core, "timers.tick", nil)
	hub := hubThreads(t, c2.Core, map[string]any{})
	if len(hub) != 2 || hub[0].ID != t1 || hub[0].Reminder == nil || hub[0].Reminder.FiredTS < due {
		t.Fatalf("hub after the start = %+v", hub)
	}
	if findThread(hub, t2) != nil {
		t.Fatal("the pending snooze's thread came back")
	}
	if n := c2.count(isType("reminder.fired")); n != 1 {
		t.Fatalf("reminder.fired events = %d, want 1", n)
	}
	fired := hub[0].Reminder.FiredTS
	// Unsnooze the pending one.
	call(t, c2.Core, "reminder.clear", map[string]any{"thread_id": t2})
	c2.Shutdown()

	// Past the time t2 was snoozed to: nothing fires, t1 keeps its mark.
	clock.Advance(9 * time.Hour)
	c3 := openCore(t, dir, clock, nil)
	call(t, c3.Core, "timers.tick", nil)
	hub = hubThreads(t, c3.Core, map[string]any{})
	if n := c3.count(isType("reminder.fired")); n != 0 {
		t.Fatalf("a restart fired %d snoozes again", n)
	}
	if len(hub) != 3 || hub[0].ID != t1 || hub[0].Reminder == nil || hub[0].Reminder.FiredTS != fired {
		t.Fatalf("hub after the second start = %+v", hub)
	}
	if th := findThread(hub, t2); th == nil || th.Reminder != nil {
		t.Fatalf("unsnoozed thread = %+v", th)
	}
	// Clear the mark.
	call(t, c3.Core, "reminder.clear", map[string]any{"thread_id": t1})
	c3.Shutdown()

	clock.Advance(time.Hour)
	c4 := openCore(t, dir, clock, nil)
	defer c4.Shutdown()
	call(t, c4.Core, "timers.tick", nil)
	hub = hubThreads(t, c4.Core, map[string]any{})
	for _, th := range hub {
		if th.Reminder != nil {
			t.Fatalf("thread %s still has a snooze after Clear: %+v", th.ID, th.Reminder)
		}
	}
	if len(hub) != 3 || c4.count(isType("reminder.fired")) != 0 {
		t.Fatalf("hub after Clear = %+v", hub)
	}
	_ = g3
}

// fakeSends records scheduled sends; texts starting with "fail" fail like an unreachable network.
type fakeSends struct {
	mu   sync.Mutex
	sent []string
}

func (f *fakeSends) send(_ int64, text, _ string) (*store.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, text)
	if strings.HasPrefix(text, "fail") {
		return nil, errors.New("network not connected")
	}
	return nil, nil
}

func (f *fakeSends) count(text string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, s := range f.sent {
		if s == text {
			n++
		}
	}
	return n
}

// TestSendLaterAcrossRestart: messages that came due while the core was off are sent at the next
// start, marked sent late after two minutes; a message being sent when the core stopped is marked
// failed and not sent again; one that still cannot be sent over an hour after its time fails; a
// later start sends nothing twice.
func TestSendLaterAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	clock := restartClock()
	sends := &fakeSends{}
	base := clock.Now()
	at := func(d time.Duration) int64 { return base.Add(d).UnixMilli() }

	c1 := openCore(t, dir, clock, sends.send)
	ctx := c1.ctx
	if err := c1.Store.UpsertAccount(ctx, &store.Account{ID: "whatsapp:1", Kind: "chat", Network: "whatsapp"}); err != nil {
		t.Fatal(err)
	}
	conv, _, err := c1.Store.EnsureConversation(ctx, "!alice:most.local", "whatsapp:1", "dm")
	if err != nil {
		t.Fatal(err)
	}
	add := func(text string, due int64) int64 {
		m, err := c1.scheduleAdd(conv, text, "", "", due)
		if err != nil {
			t.Fatal(err)
		}
		return m.ID
	}
	interrupted := add("interrupted", at(5*time.Minute))
	late := add("late", at(time.Hour))
	failing := add("fail for good", at(15*time.Minute))
	retrying := add("fail for now", at(80*time.Minute))
	onTime := add("on time", at(89*time.Minute))
	future := add("tomorrow", at(20*time.Hour))
	// The core stops in the middle of sending the first one.
	clock.Advance(5 * time.Minute)
	if claimed, err := c1.Store.ClaimDueScheduled(ctx, clock.Now().UnixMilli(), true); err != nil || len(claimed) != 1 || claimed[0].ID != interrupted {
		t.Fatalf("claimed %+v, %v", claimed, err)
	}
	c1.Shutdown()
	if len(sends.sent) != 0 {
		t.Fatalf("sent before the restart: %v", sends.sent)
	}

	// The core starts again 90 minutes after the first one's time.
	clock.Advance(85 * time.Minute)
	c2 := openCore(t, dir, clock, sends.send)
	c2.waitFor(t, "scheduled.changed", startScheduledDone)
	status := func(c *Core, id int64) *store.ScheduledSend {
		m, err := c.Store.GetScheduled(c.ctx, id)
		if err != nil || m == nil {
			t.Fatalf("scheduled %d: %v", id, err)
		}
		return m
	}
	for id, want := range map[int64]string{interrupted: "failed", late: "sent_late", failing: "failed",
		retrying: "pending", onTime: "sent", future: "pending"} {
		if m := status(c2.Core, id); m.Status != want {
			t.Errorf("%q = %s (%s), want %s", m.Text, m.Status, m.Error, want)
		}
	}
	if m := status(c2.Core, interrupted); !strings.Contains(m.Error, "stopped while sending") {
		t.Errorf("interrupted error = %q", m.Error)
	}
	if sends.count("interrupted") != 0 {
		t.Error("the interrupted message was sent again")
	}
	for _, text := range []string{"late", "fail for good", "fail for now", "on time"} {
		if n := sends.count(text); n != 1 {
			t.Errorf("%q sent %d times, want 1", text, n)
		}
	}
	c2.Shutdown()

	// A later start, past the retry's hour and the last one's time: the retry fails for good, the
	// last goes out late, and nothing is sent twice.
	clock.Advance(20 * time.Hour)
	c3 := openCore(t, dir, clock, sends.send)
	defer c3.Shutdown()
	c3.waitFor(t, "scheduled.changed", startScheduledDone)
	for id, want := range map[int64]string{interrupted: "failed", late: "sent_late", failing: "failed",
		retrying: "failed", onTime: "sent", future: "sent_late"} {
		if m := status(c3.Core, id); m.Status != want {
			t.Errorf("after the second start %q = %s, want %s", m.Text, m.Status, want)
		}
	}
	for text, want := range map[string]int{"interrupted": 0, "late": 1, "fail for good": 1, "fail for now": 2, "on time": 1, "tomorrow": 1} {
		if n := sends.count(text); n != want {
			t.Errorf("%q sent %d times in all, want %d", text, n, want)
		}
	}
}

// TestReplyBankBuildsOnce: the reply bank's backfill runs at the first start, not at the next one,
// and once more only after a model update (suggested-replies.md "Backfill and Rebuild").
func TestReplyBankBuildsOnce(t *testing.T) {
	dir := t.TempDir()
	clock := newTestClock(time.Now())
	built := func(c *Core) (string, string) {
		prefs, err := c.Store.Prefs(c.ctx, repliesScope)
		if err != nil {
			t.Fatal(err)
		}
		return prefs["built_ts"], prefs["model_version"]
	}
	rebuilt := func(e map[string]any) bool { return e["type"] == "replies.progress" && e["running"] == false }

	c1 := openCore(t, dir, clock, nil)
	c1.waitFor(t, "replies.progress", rebuilt)
	ts1, v1 := built(c1.Core)
	if ts1 == "" || v1 != fmt.Sprint(replyModelVersion) {
		t.Fatalf("first start built %q, version %q", ts1, v1)
	}
	c1.Shutdown()

	clock.Advance(time.Hour)
	c2 := openCore(t, dir, clock, nil)
	c2.waitFor(t, "scheduled.changed", startScheduledDone)
	c2.replies.mu.Lock()
	running := c2.replies.running
	c2.replies.mu.Unlock()
	if ts, _ := built(c2.Core); running || ts != ts1 || c2.count(rebuilt) != 0 {
		t.Fatalf("a second start rebuilt the bank (running %v, built %s, was %s)", running, ts, ts1)
	}
	// An older model's bank is rebuilt at the next start.
	if err := c2.Store.SetPref(c2.ctx, repliesScope, "model_version", fmt.Sprint(replyModelVersion-1)); err != nil {
		t.Fatal(err)
	}
	c2.Shutdown()

	clock.Advance(time.Hour)
	c3 := openCore(t, dir, clock, nil)
	defer c3.Shutdown()
	c3.waitFor(t, "replies.progress", rebuilt)
	if ts, v := built(c3.Core); ts == ts1 || v != fmt.Sprint(replyModelVersion) {
		t.Fatalf("after a model update built %q, version %q", ts, v)
	}
}

// TestEventReminderAcrossRestart: an event reminder that came due while the core was off fires once
// at the next start while its event has not ended (calendar-meetings.md "Event reminders"); a
// further start does not repeat it.
func TestEventReminderAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UnixMilli()
	const minute = int64(60_000)
	c1 := openCore(t, dir, nil, nil)
	req := devicecalendar.Request{
		Network: "androidcalendar", WindowStart: now - 24*60*minute, WindowEnd: now + 24*60*minute,
		Calendars: []devicecalendar.Calendar{
			{ID: "1", AccountName: "alice@example.com", AccountType: "com.google", Name: "Personal", Owner: "alice@example.com", Access: 700, Visible: true},
		},
		Instances: []devicecalendar.Instance{
			// Its 5-minute reminder came due 2 minutes ago.
			{EventID: "1", CalendarID: "1", Begin: now + 3*minute, End: now + 30*minute, Title: "Standup"},
			// Ended while the core was off: its reminder is not shown late.
			{EventID: "2", CalendarID: "1", Begin: now - 10*minute, End: now - minute, Title: "Coffee"},
		},
		Reminders: map[string][]int{"1": {5}, "2": {1}},
	}
	call(t, c1.Core, "calendar.device_sync", req)
	call(t, c1.Core, "calendar.set_reminders", map[string]any{"on": true})
	// The core last fired reminders 20 minutes ago, then stopped.
	if err := c1.Store.SetPref(c1.ctx, devicecalendar.PrefScope, "reminded_until", itoa64(now-20*minute)); err != nil {
		t.Fatal(err)
	}
	c1.Shutdown()

	reminded := func(e map[string]any) bool { return e["type"] == "event.reminder" }
	c2 := openCore(t, dir, nil, nil)
	c2.waitFor(t, "event.reminder", reminded)
	c2.fireCalendar()
	var titles []any
	for _, e := range c2.Events() {
		if reminded(e) {
			titles = append(titles, e["title"])
		}
	}
	if len(titles) != 1 || titles[0] != "Standup" {
		t.Fatalf("reminders after the start = %v", titles)
	}
	c2.Shutdown()

	c3 := openCore(t, dir, nil, nil)
	defer c3.Shutdown()
	c3.fireCalendar()
	if n := c3.count(reminded); n != 0 {
		t.Fatalf("a second start repeated %d reminders", n)
	}
}
