package api

import (
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"most/core/sources/devicecalendar"
	"most/core/store"
)

// setReminderMark sets how far event reminders have been posted. It holds the reminder pass's lock, so
// a pass of the core's own timer loop cannot replace the mark with the current time.
func setReminderMark(t testing.TB, c *Core, ms int64) {
	t.Helper()
	calendarFireMu.Lock()
	defer calendarFireMu.Unlock()
	if err := c.Store.SetPref(c.ctx, devicecalendar.PrefScope, "reminded_until", itoa64(ms)); err != nil {
		t.Fatal(err)
	}
}

// The phone calendar through the API: a sync, the calendar settings, and event reminders that are
// on by default, can be set globally or per calendar, and fire once with Join (calendar-meetings.md).
func TestCalendarAPI(t *testing.T) {
	c, events := newBareCore(t)
	now := time.Now().UnixMilli()
	const minute = int64(60_000)
	req := devicecalendar.Request{
		Network: "androidcalendar", WindowStart: now - 30*24*60*minute, WindowEnd: now + 14*24*60*minute,
		Calendars: []devicecalendar.Calendar{
			{ID: "1", AccountName: "me@gmail.com", AccountType: "com.google", Name: "Personal", Owner: "me@gmail.com", Access: 700, Visible: true},
			{ID: "2", AccountName: "me@gmail.com", AccountType: "com.google", Name: "Holidays", Access: 200, Visible: true},
			{ID: "3", AccountName: "me@work.com", AccountType: "com.google", Name: "Work", Owner: "me@work.com", Access: 700, Visible: true},
		},
		Instances: []devicecalendar.Instance{
			// Starts in 5 minutes, with a 10-minute reminder (already due) and a 1-minute one.
			{EventID: "2", CalendarID: "1", Begin: now + 5*minute, End: now + 35*minute, Title: "Team sync",
				Description: "https://teams.microsoft.com/l/meetup-join/19%3ameeting_abc%40thread.v2/0"},
			// Declined: never reminds.
			{EventID: "4", CalendarID: "1", Begin: now + 6*minute, End: now + 16*minute, Title: "Declined thing", SelfStatus: 2},
			// On the work calendar, starting in 3 minutes with a 5-minute reminder.
			{EventID: "5", CalendarID: "3", Begin: now + 3*minute, End: now + 30*minute, Title: "Standup"},
		},
		Reminders: map[string][]int{"2": {10, 1}, "4": {10}, "5": {5}},
	}
	var res devicecalendar.Result
	if err := json.Unmarshal(call(t, c, "calendar.device_sync", req), &res); err != nil || res.Events != 3 {
		t.Fatalf("sync: %+v %v", res, err)
	}

	var settings CalendarSettings
	_ = json.Unmarshal(call(t, c, "calendar.settings", nil), &settings)
	if !settings.Reminders || len(settings.Calendars) != 3 || !settings.Calendars[0].On || settings.Calendars[1].On || !settings.Calendars[0].Notify {
		t.Fatalf("settings: %+v", settings)
	}
	_ = json.Unmarshal(call(t, c, "calendar.set_calendar", map[string]any{"id": "2", "on": true}), &settings)
	if !settings.Calendars[1].On {
		t.Errorf("switched on: %+v", settings)
	}

	// With no stored choice, the future personal alert is scheduled normally.
	c.fireCalendar()
	if next := c.nextCalendarDue(); next != now+3*minute {
		t.Fatalf("next activity with default settings = %d, want %d", next, now+3*minute)
	}
	_ = json.Unmarshal(call(t, c, "calendar.set_reminders", map[string]any{"on": false}), &settings)
	if settings.Reminders || settings.Calendars[0].Notify || c.nextCalendarDue() != now+3*minute {
		t.Fatalf("explicit global off: %+v", settings)
	}

	// A due alert is suppressed while reminders are explicitly off.
	setReminderMark(t, c, now-6*minute)
	c.fireCalendar()
	if n := countType(events(), "event.reminder"); n != 0 {
		t.Fatalf("reminders while off: %d", n)
	}
	// Turned on for the work calendar only, from now: its 5-minute reminder (due 2 minutes ago)
	// does not fire, and nothing of the personal calendar is due.
	_ = json.Unmarshal(call(t, c, "calendar.set_notify", map[string]any{"id": "3", "on": true}), &settings)
	if !settings.Calendars[2].Notify || settings.Calendars[0].Notify {
		t.Fatalf("per-calendar notify: %+v", settings)
	}
	if next := c.nextCalendarDue(); next != now+3*minute {
		t.Errorf("start still wakes even without a pending notification: next %d", next)
	}
	setReminderMark(t, c, now-6*minute)
	c.fireCalendar()
	var fired []map[string]any
	for _, e := range events() {
		if e["type"] == "event.reminder" {
			fired = append(fired, e)
		}
	}
	if len(fired) != 1 || fired[0]["title"] != "Standup" || fired[0]["network"] != "androidcalendar" {
		t.Fatalf("only the work calendar reminds: %+v", fired)
	}

	// Globally on, with the work calendar switched off: the personal 10-minute reminder fires once,
	// with its Join link; the declined event does not remind.
	_ = json.Unmarshal(call(t, c, "calendar.set_notify", map[string]any{"id": "3", "on": false}), &settings)
	_ = json.Unmarshal(call(t, c, "calendar.set_reminders", map[string]any{"on": true}), &settings)
	if !settings.Reminders || !settings.Calendars[0].Notify || settings.Calendars[2].Notify {
		t.Fatalf("global reminders with a calendar off: %+v", settings)
	}
	setReminderMark(t, c, now-6*minute)
	c.fireCalendar()
	c.fireCalendar()
	fired = nil
	for _, e := range events() {
		if e["type"] == "event.reminder" {
			fired = append(fired, e)
		}
	}
	if len(fired) != 2 || fired[1]["title"] != "Team sync" || fired[1]["join_kind"] != "teams" || fired[1]["minutes"] != float64(10) {
		t.Fatalf("fired: %+v", fired)
	}

	// Enable reminders for shown calendars without changing a hidden calendar’s override.
	call(t, c, "calendar.set_calendar", map[string]any{"id": "2", "on": false})
	call(t, c, "calendar.set_notify", map[string]any{"id": "2", "on": false})
	call(t, c, "calendar.set_reminders", map[string]any{"on": false})
	if err := json.Unmarshal(call(t, c, "calendar.enable_all_reminders", nil), &settings); err != nil {
		t.Fatal(err)
	}
	if !settings.Reminders || !settings.Calendars[0].Notify || settings.Calendars[1].Notify || !settings.Calendars[2].Notify {
		t.Fatalf("enable reminders for shown calendars: %+v", settings)
	}
}

// A due event reminder fires once (calendar-meetings.md "Event reminders"), also when the pass that
// fired it could not save how far reminders have fired: the next passes do not post it again, and
// the mark is saved once the store takes it.
func TestCalendarReminderFiresOnceWhenItsMarkCannotBeSaved(t *testing.T) {
	c, events := newBareCore(t)
	now := time.Now().UnixMilli()
	const minute = int64(60_000)
	call(t, c, "calendar.device_sync", devicecalendar.Request{
		Network: "androidcalendar", WindowStart: now - 24*60*minute, WindowEnd: now + 24*60*minute,
		Calendars: []devicecalendar.Calendar{
			{ID: "1", AccountName: "alice@example.com", AccountType: "com.google", Name: "Personal", Owner: "alice@example.com", Access: 700, Visible: true},
		},
		// Starts in 3 minutes with a 5-minute reminder, due 2 minutes ago.
		Instances: []devicecalendar.Instance{{EventID: "7", CalendarID: "1", Begin: now + 3*minute, End: now + 30*minute, Title: "Standup"}},
		Reminders: map[string][]int{"7": {5}},
	})
	mark := itoa64(now - 6*minute)
	// Under the pass's lock, so a pass of the core's own timer loop sees both or neither.
	calendarFireMu.Lock()
	err := c.Store.SetPref(c.ctx, devicecalendar.PrefScope, "reminded_until", mark)
	for _, op := range []string{"INSERT", "UPDATE"} {
		if err == nil {
			_, err = c.Store.DB.ExecContext(c.ctx, `CREATE TRIGGER test_calendar_mark_`+op+` BEFORE `+op+` ON most_pref
				WHEN NEW.key = 'reminded_until' BEGIN SELECT RAISE(ABORT, 'test: the mark cannot be saved'); END`)
		}
	}
	calendarFireMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	c.fireCalendar()
	if n := countType(events(), "event.reminder"); n != 1 {
		t.Fatalf("the due reminder fired %d times", n)
	}
	if prefs, err := c.Store.Prefs(c.ctx, devicecalendar.PrefScope); err != nil || prefs["reminded_until"] != mark {
		t.Fatalf("the mark moved although it could not be saved: %q %v", prefs["reminded_until"], err)
	}
	c.fireCalendar()
	c.fireCalendar()
	if n := countType(events(), "event.reminder"); n != 1 {
		t.Fatalf("passes after an unsaved mark fired the reminder again: %d", n)
	}
	for _, op := range []string{"INSERT", "UPDATE"} {
		if _, err := c.Store.DB.ExecContext(c.ctx, `DROP TRIGGER test_calendar_mark_`+op); err != nil {
			t.Fatal(err)
		}
	}
	c.fireCalendar()
	prefs, err := c.Store.Prefs(c.ctx, devicecalendar.PrefScope)
	if err != nil || prefs["reminded_until"] == mark {
		t.Fatalf("the mark was not saved once the store took it: %q %v", prefs["reminded_until"], err)
	}
	if n := countType(events(), "event.reminder"); n != 1 {
		t.Fatalf("saving the mark fired the reminder again: %d", n)
	}
}

// Turning reminders on moves the mark reminders fire from. The reminder pass reads that mark and
// writes it back under its lock, so the setting waits for a running pass instead of being
// overwritten by it.
func TestCalendarReminderSettingWaitsForARunningReminderPass(t *testing.T) {
	c, _ := newBareCore(t)
	mark := func() string {
		t.Helper()
		prefs, err := c.Store.Prefs(c.ctx, devicecalendar.PrefScope)
		if err != nil {
			t.Error(err)
		}
		return prefs["reminded_until"]
	}
	// The mark is set under the lock: a pass of the core's own timer loop would move it.
	calendarFireMu.Lock()
	if err := c.Store.SetPref(c.ctx, devicecalendar.PrefScope, "reminded_until", "1"); err != nil {
		calendarFireMu.Unlock()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- c.setReminderPref("reminders", "on") }()
	select {
	case err := <-done:
		calendarFireMu.Unlock()
		t.Fatalf("the setting was saved while a reminder pass held its lock (%v)", err)
	case <-time.After(300 * time.Millisecond):
	}
	if got := mark(); got != "1" {
		calendarFireMu.Unlock()
		t.Fatalf("the mark moved to %q while a reminder pass held its lock", got)
	}
	calendarFireMu.Unlock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the setting was never saved")
	}
	if got := mark(); got == "1" {
		t.Fatal("turning reminders on did not move the mark")
	}
}

// The reminder settings, the reminder pass and the notice replay read the core's one clock:
// reminders turned on at a moment fire from that moment.
func TestCalendarReminderSettingsFollowTheCoreClock(t *testing.T) {
	const minute = int64(60_000)
	start := time.Date(2020, 3, 10, 12, 0, 0, 0, time.UTC).UnixMilli()
	var clock atomic.Int64
	clock.Store(start)
	c, events := newBareCoreWith(t, func() time.Time { return time.UnixMilli(clock.Load()) }, time.UTC)
	call(t, c, "calendar.device_sync", devicecalendar.Request{
		Network: "androidcalendar", WindowStart: start - 24*60*minute, WindowEnd: start + 24*60*minute,
		Calendars: []devicecalendar.Calendar{
			{ID: "1", AccountName: "alice@example.com", AccountType: "com.google", Name: "Personal", Owner: "alice@example.com", Access: 700, Visible: true},
		},
		// Starts in 20 minutes with a 5-minute reminder, due in 15.
		Instances: []devicecalendar.Instance{{EventID: "7", CalendarID: "1", Begin: start + 20*minute, End: start + 50*minute, Title: "Standup"}},
		Reminders: map[string][]int{"7": {5}},
	})
	mark := func() string {
		t.Helper()
		prefs, err := c.Store.Prefs(c.ctx, devicecalendar.PrefScope)
		if err != nil {
			t.Fatal(err)
		}
		return prefs["reminded_until"]
	}
	call(t, c, "calendar.set_reminders", map[string]any{"on": false})
	call(t, c, "calendar.set_reminders", map[string]any{"on": true})
	if got := mark(); got != itoa64(start) {
		t.Fatalf("reminders turned on at %d start from %s", start, got)
	}

	clock.Store(start + 16*minute)
	c.fireCalendar()
	if n := countType(events(), "event.reminder"); n != 1 {
		t.Fatalf("the reminder that came due after reminders were turned on fired %d times", n)
	}
	var pending []map[string]any
	if err := json.Unmarshal(call(t, c, "calendar.pending_reminders", nil), &pending); err != nil || len(pending) != 1 {
		t.Fatalf("the fired reminder of an event that has not ended is replayed %d times (%v)", len(pending), err)
	}
	var candidates []calendarReminderAvatarKey
	if err := json.Unmarshal(call(t, c, "calendar.reminder_avatar_candidates", nil), &candidates); err != nil || len(candidates) != 1 {
		t.Fatalf("artwork is prepared for %d reminders around now (%v)", len(candidates), err)
	}

	clock.Store(start + 17*minute)
	call(t, c, "calendar.set_notify", map[string]any{"id": "1", "on": false})
	call(t, c, "calendar.enable_all_reminders", nil)
	if got := mark(); got != itoa64(start+17*minute) {
		t.Fatalf("reminders turned on for every calendar at %d start from %s", start+17*minute, got)
	}
}

func countType(evts []map[string]any, typ string) int {
	n := 0
	for _, e := range evts {
		if e["type"] == typ {
			n++
		}
	}
	return n
}

func itoa64(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestCalendarParticipantChatsRejectInactiveProfile(t *testing.T) {
	c, _ := newBareCore(t)
	payload := map[string]any{"profile_id": store.EverythingProfile, "emails": []string{"fixture@example.com"}}
	if callErr(c, "calendar.participant_chats", payload) == "" {
		t.Fatal("requested profile bypassed active profile")
	}
	payload["profile_id"] = store.GlobalProfile
	if raw := call(t, c, "calendar.participant_chats", payload); string(raw) != "{}" {
		t.Fatalf("unmatched addresses should return an empty object: %s", raw)
	}
}

func TestCalendarParticipantAvatarsRequireActiveProfileAndVisibleCalendar(t *testing.T) {
	c, _ := newBareCore(t)
	payload := map[string]any{
		"profile_id": store.EverythingProfile, "calendar_id": "1", "account_id": "androidcalendar:fixture",
		"emails": []string{"fixture@example.com"},
	}
	if err := callErr(c, "calendar.participant_avatars", payload); err == "" {
		t.Fatal("requested profile bypassed active profile")
	}
	payload["profile_id"] = store.GlobalProfile
	if raw := call(t, c, "calendar.participant_avatars", payload); string(raw) != "[]" {
		t.Fatalf("unavailable calendar should return no avatar matches: %s", raw)
	}
	payload["emails"] = make([]string, 9)
	if err := callErr(c, "calendar.participant_avatars", payload); err == "" {
		t.Fatal("accepted an unbounded avatar request")
	}
}

func TestCalendarParticipantContactsRequireActiveProfileAndBoundTheBatch(t *testing.T) {
	c, _ := newBareCore(t)
	payload := map[string]any{"profile_id": store.EverythingProfile, "emails": []string{"fixture@example.com"}}
	if callErr(c, "calendar.participant_contacts", payload) == "" {
		t.Fatal("requested profile bypassed active profile")
	}
	payload["profile_id"] = store.GlobalProfile
	if raw := call(t, c, "calendar.participant_contacts", payload); string(raw) != "{}" {
		t.Fatalf("unmatched addresses should return an empty object: %s", raw)
	}
	if err := c.Store.SetPref(c.ctx, "", "profile.active", "deleted-fixture-profile"); err != nil {
		t.Fatal(err)
	}
	if raw := call(t, c, "calendar.participant_contacts", payload); string(raw) != "{}" {
		t.Fatalf("Global fallback no longer accepts participant reads: %s", raw)
	}
	payload["emails"] = make([]string, 101)
	if callErr(c, "calendar.participant_contacts", payload) == "" {
		t.Fatal("accepted an unbounded contact request")
	}
}
