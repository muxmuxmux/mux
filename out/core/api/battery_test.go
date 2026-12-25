package api

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"most/core/store"
	"most/core/wakepolicy"
)

// TestChooseWake (battery.md "Alarms on Android"): a stretched keepalive asks for an inexact alarm
// at 4/7 of its interval after the last check, so Android's up-to-75 % delay still lands by its due time; an exact
// schedule before that due time takes the alarm instead; exact schedules are never deferred.
func TestChooseWake(t *testing.T) {
	const now = int64(1_000_000)
	min := int64(time.Minute / time.Millisecond)
	ka := timerDue{"keepalive", now + 7*min, true}
	cases := []struct {
		name  string
		dues  []timerDue
		exact bool // the keepalive interval is exact
		want  int64
		wantX bool
		owner string
	}{
		{"exact keepalive", []timerDue{ka}, true, now + 7*min, true, "keepalive"},
		{"inexact keepalive", []timerDue{ka}, false, now + 4*min, false, "keepalive"},
		{"snooze before the keepalive's due time", []timerDue{ka, {"snooze", now + 5*min, true}}, false, now + 5*min, true, "snooze"},
		{"snooze after it", []timerDue{ka, {"snooze", now + 9*min, true}}, false, now + 4*min, false, "keepalive"},
		{"polls never count", []timerDue{ka, {"github", now + min, false}}, false, now + 4*min, false, "keepalive"},
		{"overdue keepalive", []timerDue{{"keepalive", now - min, true}}, false, now, false, "keepalive"},
		{"exact schedules only", []timerDue{{"send_later", now + 3*min, true}, {"requests", now + min, false}}, false, now + 3*min, true, "send_later"},
	}
	for _, c := range cases {
		var interval int64
		if !c.exact {
			interval = 7 * min
		}
		due, exact, owner := chooseWake(now, c.dues, interval)
		if due != c.want || exact != c.wantX || owner != c.owner {
			t.Errorf("%s: %d %v %s, want %d %v %s", c.name, due-now, exact, owner, c.want-now, c.wantX, c.owner)
		}
		// The latest delivery of an inexact alarm (75 % of its delay late) never passes the keepalive.
		if !exact && due+(due-now)*3/4 > ka.due && c.dues[0].due > now {
			t.Errorf("%s: inexact alarm may land after the keepalive", c.name)
		}
	}
}

// TestInexactWakeIsStable: re-arming later asks for the same inexact time, so repeated announcements
// around a start leave one alarm.
func TestInexactWakeIsStable(t *testing.T) {
	min := int64(time.Minute / time.Millisecond)
	dues := []timerDue{{"keepalive", 10 * min, true}}
	a, _, _ := chooseWake(3*min, dues, 7*min)
	b, _, _ := chooseWake(5*min, dues, 7*min)
	if a != b || a != 7*min {
		t.Fatalf("inexact wake moved: %d then %d", a, b)
	}
}

// TestBatterySettingsAndStatus: battery.set normalizes and keeps the settings; battery.status
// answers the policy's decision and every background feature.
func TestBatterySettingsAndStatus(t *testing.T) {
	c, _ := newBareCore(t)
	var st BatteryStatus
	if err := json.Unmarshal(call(t, c, "battery.status", nil), &st); err != nil {
		t.Fatal(err)
	}
	if st.Settings != wakepolicy.DefaultSettings() || st.Decision.Level != wakepolicy.LevelBalanced {
		t.Fatalf("defaults = %+v", st.Settings)
	}
	if len(st.Features) < 10 || st.Features[0].ID != "keepalive" {
		t.Fatalf("features = %+v", st.Features)
	}
	if err := json.Unmarshal(call(t, c, "battery.set", map[string]any{"level": "saver", "max_minutes": 4, "night": "22:30-06:00"}), &st); err != nil {
		t.Fatal(err)
	}
	if st.Settings != (wakepolicy.Settings{Level: "saver", MaxMinutes: 4, Night: "22:30-06:00", NearbyMinutes: 3}) {
		t.Fatalf("set = %+v", st.Settings)
	}
	call(t, c, "battery.set", map[string]any{"max_minutes": 60})
	c.battery.settings = nil // read back from the store
	if s := c.batterySettings(); s.MaxMinutes != 10 || s.Level != "saver" {
		t.Fatalf("stored = %+v", s)
	}
}

// TestAllChatsMuted: an account counts as muted through its chats only when it has chats and none
// of them is unmuted; another account's chats do not count.
func TestAllChatsMuted(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	for _, id := range []string{"whatsapp:1", "signal:1"} {
		network, _, _ := strings.Cut(id, ":")
		if err := c.Store.UpsertAccount(ctx, &store.Account{ID: id, Kind: "chat", Network: network}); err != nil {
			t.Fatal(err)
		}
	}
	if c.allChatsMuted(ctx, "whatsapp:1") {
		t.Fatal("an account with no chats counts as all muted")
	}
	var last int64
	for _, room := range []string{"!alice:most.local", "!bob:most.local"} {
		id, _, err := c.Store.EnsureConversation(ctx, room, "whatsapp:1", "dm")
		if err != nil {
			t.Fatal(err)
		}
		last = id
	}
	if _, _, err := c.Store.EnsureConversation(ctx, "!carol:most.local", "signal:1", "dm"); err != nil {
		t.Fatal(err)
	}
	if c.allChatsMuted(ctx, "whatsapp:1") {
		t.Fatal("unmuted chats count as all muted")
	}
	if _, err := c.Store.DB.ExecContext(ctx, `UPDATE most_conversation SET muted = 1 WHERE account_id = 'whatsapp:1'`); err != nil {
		t.Fatal(err)
	}
	if !c.allChatsMuted(ctx, "whatsapp:1") || c.allChatsMuted(ctx, "signal:1") {
		t.Fatal("only the account whose every chat is muted counts")
	}
	if _, err := c.Store.DB.ExecContext(ctx, `UPDATE most_conversation SET muted = 0 WHERE id = ?`, last); err != nil {
		t.Fatal(err)
	}
	if c.allChatsMuted(ctx, "whatsapp:1") {
		t.Fatal("one unmuted chat still counts as all muted")
	}
}

// TestPollsFollowThePolicy (battery.md "Polls"): with the screen off and Battery Saver on, polls
// wait for a device wake and no longer drive the core's timer loop; a device wake lets them run.
func TestPollsFollowThePolicy(t *testing.T) {
	c, _ := newBareCore(t)
	call(t, c, "app.visible", map[string]bool{"visible": false})
	poll := time.Now().Add(-time.Minute).UnixMilli() // overdue
	c.requests.mu.Lock()
	c.requests.next = map[string]time.Time{"discord:1": time.UnixMilli(poll)}
	c.requests.mu.Unlock()
	if !c.pollsAllowed() {
		t.Fatal("polls held with the screen on")
	}
	call(t, c, "device.state", map[string]any{"screen_on": false, "power_save": true, "network": "wifi", "reason": "screen_off"})
	if c.pollsAllowed() {
		t.Fatal("polls allowed under Battery Saver with the screen off")
	}
	if d := c.wakeDecision(); d.PollMode != wakepolicy.PollOnWake || d.PollReason != "Battery Saver on → polls on wake only" {
		t.Fatalf("decision = %s %q", d.PollMode, d.PollReason)
	}
	if next, _ := c.nextLoopDue(); next == poll {
		t.Fatal("a held poll drives the timer loop")
	}
	call(t, c, "device.state", map[string]any{"screen_on": true, "power_save": true, "network": "wifi", "reason": "screen_on", "wake": true})
	if !c.pollsAllowed() {
		t.Fatal("polls held after a device wake")
	}
	var hist struct {
		Wakes []wakepolicy.Wake `json:"wakes"`
	}
	_ = json.Unmarshal(call(t, c, "battery.history", nil), &hist)
	if len(hist.Wakes) == 0 || hist.Wakes[0].Trigger != "screen_on" || hist.Wakes[0].Reason == "" {
		t.Fatalf("history = %+v", hist.Wakes)
	}
}

// TestThrottledPolls: Balanced with the screen off lets one poll pass run, then holds the next for
// 30 minutes.
func TestThrottledPolls(t *testing.T) {
	c, _ := newBareCore(t)
	call(t, c, "app.visible", map[string]bool{"visible": false})
	call(t, c, "battery.set", map[string]any{"night": "off"})
	call(t, c, "device.state", map[string]any{"screen_on": false, "network": "wifi", "reason": "screen_off"})
	if d := c.wakeDecision(); d.PollMode != wakepolicy.PollThrottle {
		t.Fatalf("poll mode = %s (%s)", d.PollMode, d.PollReason)
	}
	if !c.pollsAllowed() {
		t.Fatal("the first pass is held")
	}
	c.markPollPass()
	if c.pollsAllowed() {
		t.Fatal("a second pass within 30 minutes")
	}
	if held := c.pollsHeldUntil(); held < time.Now().Add(29*time.Minute).UnixMilli() {
		t.Fatalf("held until %v", time.UnixMilli(held))
	}
}

// TestThrottleAcrossRestart: the last poll pass is kept, so a core restarted within the throttle's
// 30 minutes holds its polls instead of starting a pass at once (battery.md "Polls").
func TestThrottleAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	clock := newTestClock(time.Now())
	screenOff := func(c *Core) {
		call(t, c, "app.visible", map[string]bool{"visible": false})
		call(t, c, "battery.set", map[string]any{"night": "off"})
		call(t, c, "device.state", map[string]any{"screen_on": false, "network": "wifi", "reason": "screen_off"})
	}
	c1 := openCore(t, dir, clock, nil)
	screenOff(c1.Core)
	if !c1.pollsAllowed() {
		t.Fatal("the first pass is held")
	}
	c1.markPollPass()
	c1.Shutdown()

	c2 := openCore(t, dir, clock, nil)
	defer c2.Shutdown()
	screenOff(c2.Core)
	if d := c2.wakeDecision(); d.PollMode != wakepolicy.PollThrottle {
		t.Fatalf("poll mode = %s (%s)", d.PollMode, d.PollReason)
	}
	if c2.pollsAllowed() {
		t.Fatal("a restart started a poll pass within 30 minutes of the last")
	}
	if held := c2.pollsHeldUntil(); held < time.Now().Add(29*time.Minute).UnixMilli() {
		t.Fatalf("held until %v", time.UnixMilli(held))
	}

	// A kept time ahead of the clock (the clock was set back) does not hold polls.
	if err := c2.Store.SetPref(c2.ctx, batteryScope, lastPollPassPref, strconv.FormatInt(time.Now().Add(time.Hour).UnixMilli(), 10)); err != nil {
		t.Fatal(err)
	}
	c2.battery.mu.Lock()
	c2.battery.lastPollPass, c2.battery.passLoaded = time.Time{}, false
	c2.battery.mu.Unlock()
	if !c2.pollsAllowed() {
		t.Fatal("a last pass in the future held polls")
	}
}

// TestUnlockAndScreenOffSince: the core records when the screen went off and the last unlock.
func TestUnlockAndScreenOffSince(t *testing.T) {
	c, _ := newBareCore(t)
	call(t, c, "device.state", map[string]any{"screen_on": true, "network": "wifi", "reason": "unlock"})
	call(t, c, "device.state", map[string]any{"screen_on": false, "network": "cellular", "reason": "screen_off", "battery_pct": 12,
		"dnd": "alarms", "dnd_bypass": true, "metered": true, "notifications_off": true, "muted_channels": []string{"telegram", "whatsapp:1"}})
	sig := c.battery.signals
	if !sig.DNDBypass || !sig.Metered || !sig.NotificationsOff || len(sig.MutedChannels) != 2 {
		t.Fatalf("signals = %+v", sig)
	}
	in := c.policyInputs(c.batterySettings())
	if in.LastUnlock.IsZero() || in.ScreenOffSince.IsZero() || in.BatteryPct != 12 || in.DND != "alarms" || in.ScreenOn || !in.Metered || !in.DNDBypass {
		t.Fatalf("inputs = %+v", in)
	}
}

func TestDeviceWakeRearmsAlreadyServedConnectionAlarm(t *testing.T) {
	clock := newTestClock(time.Now())
	c, events := newBareCoreWith(t, clock.Now, nil)
	params := deviceParams{DeviceState: DeviceState{ScreenOn: true, Network: "wifi"}, Reason: "network"}
	c.deviceState(params)
	c.battery.mu.Lock()
	c.battery.cached = &wakepolicy.Decision{
		ConnectionSec: 60, Exact: true,
		Accounts: []wakepolicy.AccountDecision{{Account: wakepolicy.Account{ID: "fixture"}, IntervalSec: 60}},
	}
	c.battery.cachedAt = time.Now()
	c.battery.mu.Unlock()

	original, exact, err := c.nextWake()
	if err != nil || !exact || original != clock.Now().Add(time.Minute).UnixMilli() {
		t.Fatalf("fixture alarm: %d exact %t, %v", original, exact, err)
	}
	clock.Advance(40 * time.Second)
	before := len(events())
	params.Wake = true
	c.deviceState(params)
	want := clock.Now().Add(time.Minute).UnixMilli()
	for _, e := range events()[before:] {
		if e["type"] == "timers.next" && e["due_ts"] == float64(want) && e["exact"] == true {
			return
		}
	}
	t.Fatalf("recovery did not replace served connection alarm %d with %d", original, want)
}

func TestAwakeKeepaliveReplacesAlreadyArmedAlarm(t *testing.T) {
	for _, fixture := range []struct {
		name     string
		reminder bool
	}{
		{name: "next connection check"},
		{name: "earlier exact reminder", reminder: true},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			start := time.Now()
			clock := newTestClock(start)
			fixtureCore := openCore(t, t.TempDir(), clock, nil)
			t.Cleanup(fixtureCore.Shutdown)
			fixtureCore.waitFor(t, "scheduled startup", startScheduledDone)
			c, events := fixtureCore.Core, fixtureCore.Events
			c.battery.mu.Lock()
			c.battery.cached = &wakepolicy.Decision{
				ConnectionSec: 60, Exact: true, PollMode: wakepolicy.PollOnWake,
				Accounts: []wakepolicy.AccountDecision{{Account: wakepolicy.Account{ID: "fixture"}, IntervalSec: 60}},
			}
			c.battery.cachedAt = time.Now()
			c.battery.mu.Unlock()

			want := start.Add(115 * time.Second).UnixMilli()
			if fixture.reminder {
				conv := groupConversation(t, c, "!alarm-fixture:most.local", "Fixture")
				want = start.Add(75 * time.Second).UnixMilli()
				if err := c.Store.SetReminder(c.ctx, "c:"+strconv.FormatInt(conv, 10), want, true, false); err != nil {
					t.Fatal(err)
				}
			}
			c.publishNextTimer()
			original, exact, err := c.nextWake()
			if err != nil || !exact || original != start.Add(time.Minute).UnixMilli() {
				t.Fatalf("fixture alarm: %d exact %t, %v", original, exact, err)
			}

			// An already-awake pass can claim the check in its existing five-second slack.
			clock.Advance(55 * time.Second)
			before := len(events())
			if work := c.runDue("timer"); len(work) == 0 || work[0] != "keepalive" {
				t.Fatalf("awake pass did not serve the check: %v", work)
			}
			for _, event := range events()[before:] {
				if event["type"] == "timers.next" && event["due_ts"] == float64(want) && event["exact"] == true {
					return
				}
			}
			t.Fatalf("awake pass left Android's old alarm at %d instead of publishing %d", original, want)
		})
	}
}

// batteryWallOnly reports whether t carries no monotonic clock reading.
func batteryWallOnly(t time.Time) bool { return t == t.Round(0) }

// TestWakePolicyTimesCountSleep: Go's monotonic clock stops while Android sleeps, and two readings
// that both carry one are compared on it. Every time the wake policy keeps or compares across a
// sleep is therefore a wall-clock time, so the hours asleep count toward the last-use stretch
// (battery.md "Connection check", rules 7 to 9), the 30-minute poll throttle and the wake window
// (battery.md "Polls").
func TestWakePolicyTimesCountSleep(t *testing.T) {
	c, _ := newBareCore(t)
	call(t, c, "app.visible", map[string]bool{"visible": false})
	call(t, c, "battery.set", map[string]any{"night": "off"})
	call(t, c, "device.state", map[string]any{"screen_on": false, "network": "wifi", "reason": "screen_off"})
	if in := c.policyInputs(c.batterySettings()); !batteryWallOnly(in.Now) {
		t.Fatal("the policy measures the time since the last use on the monotonic clock")
	}
	b := &c.battery
	cached := false
	for i := 0; i < 100 && !cached; i++ {
		c.wakeDecision()
		b.mu.Lock()
		cached = b.cached != nil
		b.mu.Unlock()
	}
	if !cached {
		t.Fatal("no decision was cached")
	}
	c.markPollPass()
	c.openPollWindow()
	b.mu.Lock()
	cachedAt, last, until := b.cachedAt, b.lastPollPass, b.wakeUntil
	b.mu.Unlock()
	if !batteryWallOnly(cachedAt) || !batteryWallOnly(last) || !batteryWallOnly(until) {
		t.Fatalf("kept on the monotonic clock: decision %v, last poll pass %v, wake window %v", cachedAt, last, until)
	}
}

// TestWakePolicyTimesAheadOfTheClock: a clock set back leaves the kept wall-clock times ahead of
// it. They then hold nothing: polls are not held for longer than the throttle, the wake window
// does not stay open, and a decision is not served from the cache past its 15 seconds.
func TestWakePolicyTimesAheadOfTheClock(t *testing.T) {
	c, _ := newBareCore(t)
	call(t, c, "app.visible", map[string]bool{"visible": false})
	call(t, c, "battery.set", map[string]any{"night": "off"})
	call(t, c, "device.state", map[string]any{"screen_on": false, "network": "wifi", "reason": "screen_off"})
	if d := c.wakeDecision(); d.PollMode != wakepolicy.PollThrottle {
		t.Fatalf("poll mode = %s (%s)", d.PollMode, d.PollReason)
	}
	ahead := time.Now().Add(time.Hour)
	b := &c.battery
	b.mu.Lock()
	b.lastPollPass, b.passLoaded = ahead, true
	b.mu.Unlock()
	if !c.pollsAllowed() {
		t.Fatal("a last pass ahead of the clock held polls")
	}
	if held := c.pollsHeldUntil(); held != 0 {
		t.Fatalf("polls held until %v", time.UnixMilli(held))
	}

	call(t, c, "device.state", map[string]any{"screen_on": false, "power_save": true, "network": "wifi", "reason": "screen_off"})
	if d := c.wakeDecision(); d.PollMode != wakepolicy.PollOnWake {
		t.Fatalf("poll mode = %s (%s)", d.PollMode, d.PollReason)
	}
	b.mu.Lock()
	b.wakeUntil = ahead
	b.mu.Unlock()
	if c.pollsAllowed() {
		t.Fatal("a wake window ahead of the clock let held polls run")
	}

	b.mu.Lock()
	b.cached, b.cachedAt = &wakepolicy.Decision{PollMode: wakepolicy.PollThrottle, PollEverySec: 1}, ahead
	b.mu.Unlock()
	if d := c.wakeDecision(); d.PollMode != wakepolicy.PollOnWake {
		t.Fatalf("a decision cached ahead of the clock was served: %s", d.PollMode)
	}
}

// TestMacReportsNoBatteryDrain: a phone's fast drain with the screen off is an issue; on a Mac the
// display is off during the user's own work, so the same reports feed only the wake policy.
func TestMacReportsNoBatteryDrain(t *testing.T) {
	for _, mac := range []bool{false, true} {
		var ms atomic.Int64
		ms.Store(time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC).UnixMilli())
		c, _ := newBareCoreWith(t, func() time.Time { return time.UnixMilli(ms.Load()) }, time.UTC)
		c.cfg.MacHost = mac
		report := func(pct int, screenOn bool) {
			c.deviceState(deviceParams{DeviceState: DeviceState{ScreenOn: screenOn, Network: "wifi"},
				policySignals: policySignals{BatteryPct: &pct}, Reason: "power"})
		}
		report(80, false)
		ms.Add((2 * time.Hour).Milliseconds())
		report(60, true)
		if drain := c.diag.Summary().DrainOff; (drain == nil) != mac {
			t.Fatalf("mac=%v: drain with the screen off = %+v", mac, drain)
		}
		if got := c.lastDeviceState(); got == nil || !got.ScreenOn {
			t.Fatalf("mac=%v: state = %+v", mac, got)
		}
	}
}
