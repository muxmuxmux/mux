package api

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"most/core/prompts"
	"most/core/sources/devicecalendar"
	"most/core/store"
	tb "most/core/toolbroker"
)

func TestMuxAINavigationPageCatalogUsesExactKeys(t *testing.T) {
	var schema struct {
		Properties struct {
			Destination struct {
				Enum []string
			}
		}
	}
	if err := json.Unmarshal(prompts.MustTool("mux__open_screen").Input, &schema); err != nil {
		t.Fatal(err)
	}
	expected := append(slices.Clone(muxAINavigationPages), "settings", "calendar_date", "calendar_event", "account",
		"matter", "conversation", "group_profile", "thread_profile", "person", "person_activity", "person_map", "person_photos")
	actual := schema.Properties.Destination.Enum
	slices.Sort(actual)
	slices.Sort(expected)
	if !slices.Equal(expected, actual) {
		t.Fatalf("tool/app destination mismatch: got %v want %v", actual, expected)
	}
	c, _ := newBareCore(t)
	call(t, c, "app.visible", map[string]bool{"visible": true})
	open := func(kind, id string) (muxAINavigationDestination, string, error) {
		return c.muxAINavigationDestination(c.ctx, store.GlobalProfile, muxAINavigationTarget{Kind: kind, ID: id})
	}
	for _, section := range append([]string{""}, muxAINavigationSettings...) {
		dst, _, err := open("settings", section)
		if err != nil || dst.Kind != "settings" || dst.Key != section {
			t.Fatalf("Settings %q: %+v, %v", section, dst, err)
		}
	}
	for _, invalid := range [][2]string{
		{"settings", "does-not-exist"}, {"settings", "https://example.com"}, {"calendar_date", "2030-02-30"},
		{"map", "12"}, {"login", "1"}, {"calendar_event", "1"},
	} {
		if _, _, err := open(invalid[0], invalid[1]); err == nil {
			t.Fatalf("unexpected destination for %q", invalid)
		}
	}
	if dst, _, err := open("calendar_date", "1970-01-01"); err != nil || dst.Day == nil || *dst.Day != 0 {
		t.Fatalf("epoch date: %+v, %v", dst, err)
	}
}

func TestMuxAINavigationCalendarUsesSearchRefsAndRejectsHiddenCalendar(t *testing.T) {
	now := time.Date(2030, time.May, 20, 10, 0, 0, 0, time.UTC)
	c, _ := newBareCoreWith(t, func() time.Time { return now }, time.UTC)
	ctx := c.ctx
	call(t, c, "app.visible", map[string]bool{"visible": true})
	const name, accountType, calendarID = "alice@example.com", "fixture", "7"
	const nativeID = "event_fixture"
	start := now.Add(24 * time.Hour)
	act := devicecalendar.AccountID(devicecalendar.NetworkAndroid, accountType, name)
	call(t, c, "calendar.device_sync", devicecalendar.Request{
		Network: devicecalendar.NetworkAndroid,
		Calendars: []devicecalendar.Calendar{
			{ID: calendarID, AccountName: name, AccountType: accountType, Name: "Fixture", Visible: true, Access: 700},
		},
		Instances: []devicecalendar.Instance{
			{EventID: nativeID, CalendarID: calendarID, Title: "Book club", Begin: start.UnixMilli(), End: start.Add(time.Hour).UnixMilli()},
		},
		WindowStart: now.Add(-time.Hour).UnixMilli(), WindowEnd: start.Add(48 * time.Hour).UnixMilli(),
	})
	args, _ := json.Marshal(map[string]string{
		"profile_id": store.GlobalProfile, "start": start.Add(-time.Hour).Format(time.RFC3339),
		"end": start.Add(2 * time.Hour).Format(time.RFC3339), "query": "Book club",
	})
	result, err := c.mcpListCalendarEvents(ctx, &tb.Call{Source: tb.SourceMuxAI, Profile: store.GlobalProfile,
		Args: args, Grant: tb.Grant{Scopes: []tb.Scope{tb.ScopeCalendar}, AllAccounts: true}})
	if err != nil || len(result.Records) != 1 {
		t.Fatalf("Calendar search returned %+v, %v", result, err)
	}
	var refs struct {
		Event    string `json:"event_ref"`
		Calendar string `json:"calendar_ref"`
	}
	if err := json.Unmarshal(result.Records[0].Fields, &refs); err != nil || refs.Calendar != calendarRef(act, calendarID) || refs.Event == "" {
		t.Fatalf("missing exact lookup references %+v, %v", refs, err)
	}
	key := muxAINavigationTarget{Kind: "calendar_event", ID: refs.Event, CalendarRef: refs.Calendar}
	dst, anchor, err := c.muxAINavigationDestination(ctx, store.GlobalProfile, key)
	if err != nil || anchor == "" || dst.Event == nil || dst.Event.EventID != nativeID ||
		dst.Event.Start != start.UnixMilli() || dst.Event.Surfaced {
		t.Fatalf("exact future Calendar event did not resolve: %+v, %v", dst.Event, err)
	}
	wrong := key
	wrong.CalendarRef = calendarRef(act, "8")
	if _, _, err := c.muxAINavigationDestination(ctx, store.GlobalProfile, wrong); err == nil {
		t.Fatal("resolved event with a different calendar reference")
	}
	call(t, c, "calendar.workspace_visibility", map[string]any{"profile_id": store.GlobalProfile, "id": calendarID, "on": false})
	if _, _, err := c.muxAINavigationDestination(ctx, store.GlobalProfile, key); err == nil {
		t.Fatal("resolved an event in a hidden calendar")
	}
}
