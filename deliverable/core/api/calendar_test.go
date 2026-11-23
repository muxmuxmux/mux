package api

import (
	"encoding/json"
	"testing"
	"time"

	"most/core/sources/devicecalendar"
)

// The phone calendar through the API: a sync, the Agenda, the Calendars… settings and event
// reminders that fire once, with Join (calendar-meetings.md).
func TestCalendarAPI(t *testing.T) {
	c, events := newBareCore(t)
	now := time.Now().UnixMilli()
	const minute = int64(60_000)
	req := devicecalendar.Request{
		Network: "androidcalendar", WindowStart: now - 30*24*60*minute, WindowEnd: now + 14*24*60*minute,
		Calendars: []devicecalendar.Calendar{
			{ID: "1", AccountName: "me@gmail.com", AccountType: "com.google", Name: "Personal", Owner: "me@gmail.com", Access: 700, Visible: true},
			{ID: "2", AccountName: "me@gmail.com", AccountType: "com.google", Name: "Holidays", Access: 200, Visible: true},
		},
		Instances: []devicecalendar.Instance{
			// In progress: started 10 minutes ago.
			{EventID: "1", CalendarID: "1", Begin: now - 10*minute, End: now + 20*minute, Title: "Call with Nadja",
				Location: "https://zoom.us/j/1234567890"},
			// Starts in 5 minutes, with a 10-minute reminder (already due) and a 1-minute one.
			{EventID: "2", CalendarID: "1", Begin: now + 5*minute, End: now + 35*minute, Title: "Team sync",
				Description: "https://teams.microsoft.com/l/meetup-join/19%3ameeting_abc%40thread.v2/0"},
			// Tomorrow evening: outside the Agenda's 24 hours only if asked for less.
			{EventID: "3", CalendarID: "1", Begin: now + 30*60*minute, End: now + 31*60*minute, Title: "Dinner"},
			// Declined: never reminds.
			{EventID: "4", CalendarID: "1", Begin: now + 6*minute, End: now + 16*minute, Title: "Declined thing", SelfStatus: 2},
		},
		Attendees: map[string][]devicecalendar.Attendee{
			"1": {{Name: "Nadja", Email: "nadja@example.com"}},
		},
		Reminders: map[string][]int{"2": {10, 1}, "4": {10}},
	}
	var res devicecalendar.Result
	if err := json.Unmarshal(call(t, c, "calendar.device_sync", req), &res); err != nil || res.Events != 4 {
		t.Fatalf("sync: %+v %v", res, err)
	}

	var agenda []AgendaEntry
	_ = json.Unmarshal(call(t, c, "calendar.agenda", map[string]any{"from_ts": now, "to_ts": now + 24*60*minute}), &agenda)
	if len(agenda) != 3 || agenda[0].Title != "Call with Nadja" || agenda[1].Title != "Team sync" {
		t.Fatalf("agenda: %+v", agenda)
	}
	var p devicecalendar.Payload
	_ = json.Unmarshal(agenda[1].Item.Payload, &p)
	if p.JoinKind != "teams" || p.JoinURL == "" {
		t.Errorf("teams link: %+v", p)
	}
	// A profile that has nothing of the calendar's sees nothing.
	var prof struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(call(t, c, "profiles.create", map[string]any{"name": "Work"}), &prof)
	_ = json.Unmarshal(call(t, c, "calendar.agenda", map[string]any{"from_ts": now, "to_ts": now + 24*60*minute, "profile_id": prof.ID}), &agenda)
	if len(agenda) != 0 {
		t.Errorf("an empty profile's agenda: %+v", agenda)
	}

	var settings CalendarSettings
	_ = json.Unmarshal(call(t, c, "calendar.settings", nil), &settings)
	if settings.Reminders || len(settings.Calendars) != 2 || !settings.Calendars[0].On || settings.Calendars[1].On {
		t.Fatalf("settings: %+v", settings)
	}
	_ = json.Unmarshal(call(t, c, "calendar.set_calendar", map[string]any{"id": "2", "on": true}), &settings)
	if !settings.Calendars[1].On {
		t.Errorf("switched on: %+v", settings)
	}

	// Reminders are off by default: nothing fires.
	c.fireCalendar()
	if n := countType(events(), "event.reminder"); n != 0 {
		t.Fatalf("reminders while off: %d", n)
	}
	// Turned on, reminders start from now: the 10-minute one (due 5 minutes ago) does not fire.
	_ = json.Unmarshal(call(t, c, "calendar.set_reminders", map[string]any{"on": true}), &settings)
	if !settings.Reminders {
		t.Fatal("reminders not on")
	}
	if next := c.nextCalendarDue(); next != now+4*minute {
		t.Errorf("next due %d, want the 1-minute reminder at %d", next, now+4*minute)
	}
	c.fireCalendar()
	if n := countType(events(), "event.reminder"); n != 0 {
		t.Fatalf("reminders due before they were turned on fired: %d", n)
	}
	// Pretend the mark is 6 minutes old: the 10-minute reminder fires once, with its Join link;
	// the declined event does not remind.
	_ = c.Store.SetPref(c.ctx, devicecalendar.PrefScope, "reminded_until", itoa64(now-6*minute))
	c.fireCalendar()
	c.fireCalendar()
	var fired []map[string]any
	for _, e := range events() {
		if e["type"] == "event.reminder" {
			fired = append(fired, e)
		}
	}
	if len(fired) != 1 || fired[0]["title"] != "Team sync" || fired[0]["join_kind"] != "teams" || fired[0]["minutes"] != float64(10) {
		t.Fatalf("fired: %+v", fired)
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
