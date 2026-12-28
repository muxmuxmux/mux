package api

import (
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"most/core/localmx"
	"most/core/store"
)

func TestCalendarTimelineOccurrenceOpensAtEveryReachedAlert(t *testing.T) {
	const start int64 = 1_800_000_000_000
	const minute = int64(time.Minute / time.Millisecond)
	const week = 7 * 24 * 60 * minute
	var now atomic.Int64
	now.Store(start - 30*minute - 1)
	c, _ := newBareCoreWith(t, func() time.Time { return time.UnixMilli(now.Load()) }, time.UTC)
	ctx := c.ctx
	const account = "androidcalendar:fixture"
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Network: "androidcalendar", Kind: "calendar"}); err != nil {
		t.Fatal(err)
	}
	series, _, err := c.Store.EnsureConversation(ctx, "fixture-series", account, store.ConversationKindEvent)
	if err != nil {
		t.Fatal(err)
	}
	otherSeries, _, err := c.Store.EnsureConversation(ctx, "other-fixture-series", account, store.ConversationKindEvent)
	if err != nil {
		t.Fatal(err)
	}
	occurrence := func(native string, begins int64) *store.Item {
		t.Helper()
		item := &store.Item{
			ConversationID: series, AccountID: account, Kind: "event", NativeID: native, TS: begins,
			Summary: "Book club", Payload: json.RawMessage(`{"calendar_id":"5","event_id":"42","recurring":true,"reminders":[30,5]}`),
		}
		if _, err := c.Store.InsertItem(ctx, item, false); err != nil {
			t.Fatal(err)
		}
		return item
	}
	prior := occurrence("last-week", start-week)
	current := occurrence("this-week", start)
	request := func(profile string, conversationID, itemID, begins int64) map[string]any {
		return map[string]any{"profile_id": profile, "conversation_id": conversationID, "item_id": itemID, "start": begins}
	}
	read := func(profile string, conversationID, itemID, begins int64) *store.Item {
		t.Helper()
		var item *store.Item
		if err := json.Unmarshal(call(t, c, "calendar.timeline_occurrence", request(profile, conversationID, itemID, begins)), &item); err != nil {
			t.Fatal(err)
		}
		return item
	}
	if read(store.GlobalProfile, series, current.ID, start) != nil || c.muxAILinkEventSurfaced(ctx, current) {
		t.Fatal("an occurrence opened before its first alert")
	}
	for _, reached := range []int64{start - 30*minute, start - 5*minute, start} {
		now.Store(reached)
		got := read(store.GlobalProfile, series, current.ID, start)
		if got == nil || got.ID != current.ID || got.TS != start || !c.muxAILinkEventSurfaced(ctx, current) {
			t.Fatalf("at %d: the exact occurrence did not open with its scheduled start: %+v", reached, got)
		}
		// The timeline omits ActivityTS when the activity time is the scheduled start.
		activity := got.ActivityTS
		if activity == 0 {
			activity = got.TS
		}
		if activity != reached {
			t.Fatalf("at %d: the occurrence has timeline activity %d", reached, activity)
		}
	}
	if got := read(store.GlobalProfile, series, prior.ID, start-week); got == nil || got.ID != prior.ID {
		t.Fatal("the earlier occurrence of the same series did not open")
	}
	if read(store.GlobalProfile, series, current.ID, start-week) != nil ||
		read(store.GlobalProfile, series, prior.ID, start) != nil ||
		read(store.GlobalProfile, otherSeries, current.ID, start) != nil {
		t.Fatal("an occurrence opened with the wrong week or series")
	}

	profile, err := c.Store.CreateProfile(ctx, "Fixture profile", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SetAccountMember(ctx, profile.ID, account, true); err != nil {
		t.Fatal(err)
	}
	if read(store.GlobalProfile, series, current.ID, start) != nil {
		t.Fatal("an occurrence opened from a calendar outside the active profile")
	}
	if err := callErr(c, "calendar.timeline_occurrence", request(profile.ID, series, current.ID, start)); err == "" {
		t.Fatal("an occurrence opened in a requested profile that was not active")
	}
	if err := c.Store.SetPref(ctx, "", "profile.active", profile.ID); err != nil {
		t.Fatal(err)
	}
	if got := read(profile.ID, series, current.ID, start); got == nil || got.ID != current.ID {
		t.Fatal("the event did not open in its now-active calendar profile")
	}
	if err := callErr(c, "calendar.timeline_occurrence", request(store.GlobalProfile, series, current.ID, start)); err == "" {
		t.Fatal("Global opened an occurrence while a real custom profile was active")
	}
	conversation, err := c.Store.ConversationLite(ctx, series)
	if err != nil || conversation == nil {
		t.Fatalf("look up the fixture series: %v", err)
	}
	thread := store.ThreadIDOf(conversation)
	if err := c.Store.ExcludeThread(ctx, thread, profile.ID, true); err != nil {
		t.Fatal(err)
	}
	if read(profile.ID, series, current.ID, start) != nil {
		t.Fatal("an occurrence opened from a series excluded from the active profile")
	}
	if err := c.Store.ExcludeThread(ctx, thread, profile.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := c.Store.DeleteProfile(ctx, profile.ID); err != nil {
		t.Fatal(err)
	}
	if got := read(store.GlobalProfile, series, current.ID, start); got == nil || got.ID != current.ID {
		t.Fatal("the event did not open after the active profile fell back to Global")
	}
	if err := callErr(c, "calendar.timeline_occurrence", request(profile.ID, series, current.ID, start)); err == "" {
		t.Fatal("an occurrence opened from the deleted profile")
	}
	prefs, err := c.Store.Prefs(ctx, "")
	if err != nil || prefs["profile.active"] != profile.ID {
		t.Fatalf("reading the occurrence rewrote the saved profile: %v", err)
	}
	if err := c.Store.DeleteItem(ctx, current.ID); err != nil {
		t.Fatal(err)
	}
	if read(store.GlobalProfile, series, current.ID, start) != nil || c.muxAILinkEventSurfaced(ctx, current) {
		t.Fatal("a deleted occurrence still opened")
	}
}

func TestCalendarDeviceContactPublishesPhotoOnlyForSavedGuest(t *testing.T) {
	const start int64 = 1_800_000_000_000
	c, _ := newBareCoreWith(t, func() time.Time { return time.UnixMilli(start) }, time.UTC)
	ctx := c.ctx
	const calendar = "androidcalendar:fixture"
	const device = "androidcontacts:device"
	for _, account := range []*store.Account{
		{ID: calendar, Network: "androidcalendar", Kind: "calendar"},
		{ID: device, Network: "androidcontacts", Kind: "contacts"},
	} {
		if err := c.Store.UpsertAccount(ctx, account); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Store.SetAccountState(ctx, device, "CONNECTED", "", "", ""); err != nil {
		t.Fatal(err)
	}
	series, _, err := c.Store.EnsureConversation(ctx, "fixture-event", calendar, store.ConversationKindEvent)
	if err != nil {
		t.Fatal(err)
	}
	item := &store.Item{ConversationID: series, AccountID: calendar, Kind: "event", NativeID: "fixture-week", TS: start,
		Payload: json.RawMessage(`{"attendees":[{"email":"guest@example.com"}]}`)}
	if _, err := c.Store.InsertItem(ctx, item, false); err != nil {
		t.Fatal(err)
	}
	call(t, c, "app.visible", map[string]any{"visible": true})
	photo := []byte("native fixture thumbnail")
	uri := string(c.blobs.URI(localmx.BlobContentHash(photo)))
	seed := func(email, nativeEmail string, at int64) bool {
		t.Helper()
		raw := call(t, c, "calendar.participant_device_contact", map[string]any{
			"profile_id": store.GlobalProfile, "network": "androidcontacts", "conversation_id": series,
			"item_id": item.ID, "start": at, "email": email, "contact_email": nativeEmail,
			"key": "fixture-guest", "name": "Fixture guest", "photo": photo,
		})
		var added bool
		if err := json.Unmarshal(raw, &added); err != nil {
			t.Fatal(err)
		}
		return added
	}
	const guest = "guest@example.com"
	if seed("arbitrary@example.com", "arbitrary@example.com", start) ||
		seed(guest, "wrong-contact@example.com", start) || seed(guest, guest, start-1) ||
		c.blobs.HasLocalAvatar(uri) {
		t.Fatal("an unbound result stored a card or created a file")
	}
	if !seed(guest, guest, start) || !c.blobs.HasLocalAvatar(uri) {
		t.Fatal("the saved guest's exact native result did not store its thumbnail")
	}
}
