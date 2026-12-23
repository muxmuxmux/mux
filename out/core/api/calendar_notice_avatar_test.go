package api

import (
	"encoding/json"
	"testing"
	"time"

	"most/core/sources/devicecalendar"
	"most/core/store"
)

func TestCalendarReminderArtworkTracksOwnerRevisionAndInvalidation(t *testing.T) {
	c, _ := newBareCore(t)
	now := time.Now()
	start := now.Add(15 * time.Minute).UnixMilli()
	account := devicecalendar.AccountID(devicecalendar.NetworkAndroid, "test", "alice@example.com")
	work, err := c.Store.CreateProfile(c.ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	req := devicecalendar.Request{
		Network: devicecalendar.NetworkAndroid,
		Calendars: []devicecalendar.Calendar{
			{ID: "1", AccountName: "alice@example.com", AccountType: "test", Name: "Work calendar", Access: 700, Visible: true},
		},
		WindowStart: now.Add(-time.Hour).UnixMilli(),
		WindowEnd:   now.Add(time.Hour).UnixMilli(),
		Instances: []devicecalendar.Instance{
			{EventID: "42", CalendarID: "1", Title: "Team planning", Begin: start, End: now.Add(time.Hour).UnixMilli()},
			{EventID: "43", CalendarID: "1", Title: "Without an alert", Begin: start, End: now.Add(time.Hour).UnixMilli()},
		},
		Reminders: map[string][]int{"42": {5}},
	}
	sync := func() { call(t, c, "calendar.device_sync", req) }
	sync()
	member := func(on bool) {
		call(t, c, "profiles.set_account", map[string]any{"profile_id": work.ID, "account_id": account, "member": on})
	}
	member(true)
	candidate := func() calendarReminderAvatarKey {
		t.Helper()
		var got []calendarReminderAvatarKey
		if err := json.Unmarshal(call(t, c, "calendar.reminder_avatar_candidates", nil), &got); err != nil || len(got) != 1 {
			t.Fatalf("prepared candidates = %+v (%v)", got, err)
		}
		return got[0]
	}
	initial := candidate()
	if initial.ProfileID != work.ID || initial.ItemID <= 0 || len(initial.Revision) != 64 {
		t.Fatalf("wrong scoped artwork key: %+v", initial)
	}
	item, err := c.Store.GetItem(c.ctx, initial.ItemID)
	if err != nil || item == nil {
		t.Fatalf("artwork item missing: %v", err)
	}
	var p devicecalendar.Payload
	if err := json.Unmarshal(item.Payload, &p); err != nil {
		t.Fatal(err)
	}
	notice := calendarNotice{item.ID, item.TS, 5}
	event, err := c.calendarNoticeEvent(item, &p, notice, now.UnixMilli())
	if err != nil || event["avatar_key"] != initial {
		t.Fatalf("live key = %v, want %+v (%v)", event["avatar_key"], initial, err)
	}
	if event["profile_id"] != initial.ProfileID {
		t.Fatalf("notice owner = %v, want %q", event["profile_id"], initial.ProfileID)
	}
	raw, _ := json.Marshal(notice)
	if err := c.Store.SetPref(c.ctx, calendarNoticeScope, notice.key(), string(raw)); err != nil {
		t.Fatal(err)
	}
	pending, err := c.pendingCalendarNotices()
	if err != nil || len(pending) != 1 || pending[0]["avatar_key"] != initial || pending[0]["profile_id"] != initial.ProfileID {
		t.Fatalf("pending keys = %v, want %+v (%v)", pending, initial, err)
	}

	c.markPeopleDirty()
	if changed := candidate(); changed.Revision != initial.Revision || changed.Generation <= initial.Generation {
		t.Fatalf("participant invalidation did not retire the prepared key: %+v -> %+v", initial, changed)
	}
	member(false)
	if changed := candidate(); changed.ProfileID != store.GlobalProfile || changed == initial {
		t.Fatalf("released account reused the old scope: %+v", changed)
	}
	req.Instances[0].Title = "Updated team planning"
	sync()
	if changed := candidate(); changed.Revision == initial.Revision || changed.ItemID != initial.ItemID {
		t.Fatalf("changed occurrence reused the old revision: %+v", changed)
	}
	call(t, c, "calendar.set_reminders", map[string]any{"on": false})
	if got, err := c.calendarReminderAvatarCandidates(); err != nil || len(got) != 0 {
		t.Fatalf("disabled reminders prepared %d pictures (%v)", len(got), err)
	}
}
