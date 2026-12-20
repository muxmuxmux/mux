package store

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"
)

func TestInboxEventPreviewUsesSurfacedOccurrenceStartAcrossDST(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	const account = "androidcalendar:fixture"
	if err := s.UpsertAccount(ctx, &Account{ID: account, Network: "androidcalendar", Kind: "calendar"}); err != nil {
		t.Fatal(err)
	}
	conv, _, err := s.EnsureConversation(ctx, "fixture-series", account, ConversationKindEvent)
	if err != nil {
		t.Fatal(err)
	}
	zone, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	starts := []time.Time{
		time.Date(2026, 10, 26, 9, 0, 0, 0, zone),
		time.Date(2026, 11, 2, 9, 0, 0, 0, zone),
	}
	for i, start := range starts {
		item := &Item{
			AccountID: account, ConversationID: conv, Kind: "event",
			NativeID: fmt.Sprintf("fixture-occurrence-%d", i), TS: start.UnixMilli(),
			Summary: fmt.Sprintf("Book club %d", i),
			Payload: []byte(`{"recurring":true,"tz":"America/Los_Angeles","reminders":[60]}`),
		}
		if _, err := s.InsertItem(ctx, item, false); err != nil {
			t.Fatal(err)
		}
	}
	for i, start := range starts {
		surface := start.Add(-time.Hour).UnixMilli()
		if _, err := s.RefreshEventActivity(ctx, surface); err != nil {
			t.Fatal(err)
		}
		rows, err := s.ListThreads(ctx, HubFilter{})
		if err != nil || len(rows) != 1 {
			t.Fatalf("expected one surfaced series, got %d rows: %v", len(rows), err)
		}
		row := rows[0]
		if row.LastActivityTS != surface || row.PreviewEvent == nil || row.PreviewEvent.Start != start.UnixMilli() ||
			row.Preview != fmt.Sprintf("Book club %d", i) {
			t.Fatalf("occurrence %d: sort time = %d, event = %+v, preview = %q", i, row.LastActivityTS, row.PreviewEvent, row.Preview)
		}
	}
}

// A single calendar occurrence takes turns with ordinary activity in the same person thread.
func TestCalendarReachedActivityHubAndPersonPages(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	const start int64 = 1_800_000_000_000
	const minute int64 = 60_000
	first, second := start-30*minute, start-5*minute
	if _, err := s.DB.Exec(`INSERT INTO most_person(id, display_name) VALUES (1, 'Alice')`); err != nil {
		t.Fatal(err)
	}
	add := func(account, network, kind, native string, ts int64, payload string) *Item {
		t.Helper()
		if err := s.UpsertAccount(ctx, &Account{ID: account, Network: network}); err != nil {
			t.Fatal(err)
		}
		conv, _, err := s.EnsureConversation(ctx, account, account, kind)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB.Exec(`UPDATE most_conversation SET thread_kind='person', thread_person_id=1 WHERE id=?`, conv); err != nil {
			t.Fatal(err)
		}
		itemKind := map[string]string{ConversationKindEvent: "event", "email_thread": "email", "dm": "message"}[kind]
		it := &Item{AccountID: account, ConversationID: conv, Kind: itemKind,
			NativeID: native, TS: ts, Summary: native, Payload: []byte(payload)}
		if _, err := s.InsertItem(ctx, it, false); err != nil {
			t.Fatal(err)
		}
		return it
	}
	invite := add("imap:fixture", "imap", "email_thread", "Invite", first-minute, `{"calendar_invite":true}`)
	event := add("maccalendar:fixture", "maccalendar", ConversationKindEvent, "Event", start, `{"reminders":[5,30,0,5,-10]}`)
	check := func(at, activity int64, newest *Item, next int64, count int) {
		t.Helper()
		if _, err := s.RefreshEventActivity(ctx, at); err != nil {
			t.Fatal(err)
		}
		nextDue, err := s.NextEventSurface(ctx, at)
		if err != nil || nextDue != next {
			t.Fatalf("at %d: next due = %d, want %d: %v", at, nextDue, next, err)
		}
		hub, err := s.ListThreads(ctx, HubFilter{})
		if err != nil || len(hub) != 1 || hub[0].Preview != newest.Summary || hub[0].LastActivityTS != activity {
			t.Fatalf("at %d: expected the one person row at %d with %s, got %+v: %v", at, activity, newest.Summary, hub, err)
		}
		if newest == event && (hub[0].PreviewEvent == nil || hub[0].PreviewEvent.ItemID != event.ID ||
			hub[0].PreviewEvent.Start != start) {
			t.Fatalf("at %d: scheduled start or occurrence identity changed: %+v", at, hub[0].PreviewEvent)
		}
		q := TimelineQuery{activityNow: at}
		rows, err := s.ScopedPersonTimeline(ctx, 1, GlobalProfile, q)
		if err != nil || len(rows) != count || rows[len(rows)-1].Item.ID != newest.ID || rows[len(rows)-1].TS != activity {
			t.Fatalf("at %d: person timeline order mismatch: %+v: %v", at, rows, err)
		}
		for _, row := range rows {
			if row.Item.ID == event.ID && row.Item.TS != start || row.Item.ID == invite.ID && row.TS != invite.TS {
				t.Fatalf("at %d: a source timestamp changed: %+v", at, row)
			}
		}
		q.BeforeTS, q.BeforeID, q.Limit = activity, newest.ID, 1
		older, err := s.ScopedPersonTimeline(ctx, 1, GlobalProfile, q)
		if err != nil || count > 1 && (len(older) != 1 || older[0].Item.ID != rows[count-2].Item.ID) ||
			count == 1 && len(older) != 0 {
			t.Fatalf("at %d: older-page cursor: %+v %v", at, older, err)
		}
		q.BeforeTS, q.BeforeID, q.AfterTS, q.AfterID = 0, 0, activity, newest.ID
		newer, err := s.ScopedPersonTimeline(ctx, 1, GlobalProfile, q)
		if err != nil || len(newer) != 1 || newer[0].Item.ID != newest.ID {
			t.Fatalf("at %d: forward-page cursor: %+v %v", at, newer, err)
		}
	}
	check(first-1, invite.TS, invite, first, 1)
	check(first, first, event, second, 2)
	message := add("telegram:fixture", "telegram", "dm", "Later message", first+minute, "{}")
	check(message.TS, message.TS, message, second, 3)
	check(second, second, event, start, 3)
	message2 := add("telegram:fixture", "telegram", "dm", "Another message", second+minute, "{}")
	check(message2.TS, message2.TS, message2, start, 4)
	check(start, start, event, 0, 4)
}

func TestCalendarAllDayLocalStartOnlyAndRestartCatchUp(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	const account = "calendar:fixture"
	if err := s.UpsertAccount(ctx, &Account{ID: account, Network: "maccalendar", Kind: "calendar"}); err != nil {
		t.Fatal(err)
	}
	conv, _, err := s.EnsureConversation(ctx, "fixture-all-day", account, ConversationKindEvent)
	if err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 3, 8, 0, 0, 0, 0, loc)
	allDayAt := day.UnixMilli()
	start := day.Add(3 * time.Hour).UnixMilli()
	item := &Item{AccountID: account, ConversationID: conv, Kind: "event", NativeID: "all-day", TS: start,
		Payload: []byte(fmt.Sprintf(`{"all_day":true,"surface_at":%d,"reminders":[240,60,0]}`, allDayAt))}
	if _, err := s.InsertHistoricalItem(ctx, item); err != nil {
		t.Fatal(err)
	}
	// Reopen the saved database to prove a past/unapplied due time can wake a new Store.
	var sequence int
	var name, dbPath string
	if err := s.DB.QueryRow("PRAGMA database_list").Scan(&sequence, &name, &dbPath); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s = New(db)
	if next, err := s.NextEventSurface(ctx, allDayAt-1); err != nil || next != allDayAt {
		t.Fatalf("pre-midnight: next %d %v", next, err)
	}
	at := start + 1
	if next, err := s.NextEventSurface(ctx, at); err != nil || next != at {
		t.Fatalf("restart must catch up immediately: next %d %v", next, err)
	}
	if changed, err := s.RefreshEventActivity(ctx, at); err != nil || changed != 1 {
		t.Fatalf("catch-up: %d %v", changed, err)
	}
	if next, err := s.NextEventSurface(ctx, allDayAt); err != nil || next != 0 {
		t.Fatalf("after midnight, later reminders/start cannot bump an all-day occurrence: %d %v", next, err)
	}
	if changed, err := s.RefreshEventActivity(ctx, at+60_000); err != nil || changed != 0 {
		t.Fatalf("all-day refresh repeated: %d %v", changed, err)
	}
	rows, err := s.ChannelTimeline(ctx, conv, TimelineQuery{activityNow: at})
	if err != nil || len(rows) != 1 || rows[0].ID != item.ID || rows[0].TS != start || rows[0].ActivityTS != allDayAt {
		t.Fatalf("all-day schedule and activity differ across DST, got %+v: %v", rows, err)
	}
}
