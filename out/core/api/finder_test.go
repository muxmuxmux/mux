package api

import (
	"encoding/json"
	"testing"
	"time"

	"most/core/people"
	"most/core/store"
)

func finderCall[T any](t *testing.T, c *Core, method string, params any) T {
	t.Helper()
	var result T
	if err := json.Unmarshal(call(t, c, method, params), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestFinderDevicesKeepExactAccountsAndPersonLinks(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	profile, err := c.Store.CreateProfile(ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	google := finderCall[store.Account](t, c, "finder.accounts.create", map[string]any{
		"provider": store.GoogleFindHubNetwork, "name": "Devices", "profile_id": profile.ID,
	})
	apple := finderCall[store.Account](t, c, "finder.accounts.create", map[string]any{
		"provider": store.AppleFindMyNetwork, "name": "Devices",
	})
	if google.ID == apple.ID || google.State != "LOCAL" || apple.State != "LOCAL" {
		t.Fatalf("saved Find accounts are not distinct and local: %+v %+v", google, apple)
	}
	first := finderCall[finderDeviceView](t, c, "finder.devices.save", map[string]any{
		"account_id": google.ID, "profile_id": profile.ID, "name": "Alice Example",
		"status": "offline", "location": map[string]float64{"lat": 0, "lng": 1},
	})
	second := finderCall[finderDeviceView](t, c, "finder.devices.save", map[string]any{
		"account_id": apple.ID, "name": "Alice Example",
	})
	if first.IdentityID == second.IdentityID || first.PersonID == second.PersonID ||
		first.Location == nil || first.LastSeenAt != 0 || first.RecordedAt <= 0 || first.Source != "manual" {
		t.Fatalf("incorrect saved devices: %+v %+v", first.FinderDevice, second.FinderDevice)
	}
	if got := finderCall[[]finderDeviceView](t, c, "finder.devices.list", map[string]any{
		"profile_id": profile.ID,
	}); len(got) != 1 || got[0].IdentityID != first.IdentityID {
		t.Fatalf("work devices: %v", got)
	}
	if got := finderCall[*finderDeviceView](t, c, "finder.devices.thread", map[string]any{
		"conversation_id": first.ConversationID, "profile_id": store.GlobalProfile,
	}); got != nil {
		t.Fatalf("Find channel is visible outside its account scope: %+v", got)
	}
	profileChoice := map[string]any{"conversation_id": first.ConversationID, "profile_id": profile.ID, "excluded": true}
	call(t, c, "profiles.exclude", profileChoice)
	if got := finderCall[[]finderDeviceView](t, c, "finder.devices.list", map[string]any{
		"profile_id": profile.ID,
	}); len(got) != 0 {
		t.Fatal("excluded Find channel still supplies a device location")
	}
	profileChoice["excluded"] = false
	call(t, c, "profiles.exclude", profileChoice)
	if got := callErr(c, "finder.devices.save", map[string]any{
		"account_id": apple.ID, "device_id": first.DeviceID, "name": "Wrong account",
	}); got == "" {
		t.Fatal("device edit succeeded on another account")
	}
	if got := callErr(c, "finder.devices.save", map[string]any{
		"account_id": apple.ID, "name": "Broken coordinates", "location": map[string]float64{"lat": 1},
	}); got == "" {
		t.Fatal("incomplete coordinates were accepted")
	}

	identityID, _, err := c.Store.EnsureIdentity(ctx, "qrcontacts", "fixture-card", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Store.SetIdentityName(ctx, identityID, "Alice Example"); err != nil {
		t.Fatal(err)
	}
	contact, err := people.Resolve(ctx, c.Store, identityID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.people.Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	contact, _, _, err = c.Store.PersonOfIdentity(ctx, identityID)
	if err != nil {
		t.Fatal(err)
	}
	read := func(device finderDeviceView) finderDeviceView {
		return finderCall[finderDeviceView](t, c, "finder.devices.thread", map[string]any{
			"conversation_id": device.ConversationID,
		})
	}
	if one, two := read(first), read(second); one.PersonID == two.PersonID ||
		one.PersonID == contact || two.PersonID == contact {
		t.Fatal("a name merged a device with another device or person")
	}
	merged := finderCall[struct {
		PersonID int64 `json:"person_id"`
	}](t, c, "people.merge", map[string]any{"person_ids": []int64{contact, read(first).PersonID}})

	updated := finderCall[finderDeviceView](t, c, "finder.devices.save", map[string]any{
		"account_id": google.ID, "device_id": first.DeviceID, "name": "Travel phone",
		"status": "online", "last_seen_at": c.now().Add(-time.Minute).UnixMilli(),
	})
	if updated.PersonID != merged.PersonID || updated.IdentityID != first.IdentityID || updated.ConversationID != first.ConversationID ||
		len(updated.History) != 1 || updated.History[0].Status != "offline" || updated.Location != nil {
		t.Fatalf("update lost the contact link, changed identity or mishandled history: %+v", updated.FinderDevice)
	}
	if got := finderCall[[]finderDeviceView](t, c, "finder.devices.list", map[string]any{
		"profile_id": profile.ID, "person_id": merged.PersonID,
	}); len(got) != 1 || got[0].IdentityID != first.IdentityID {
		t.Fatalf("person's visible devices: %v", got)
	}
	features := finderCall[Features](t, c, "channel.features", map[string]any{"conversation_id": first.ConversationID})
	if features.Chat || features.Send || features.SendTyping || features.Media != nil {
		t.Fatalf("Find device channel can send: %+v", features)
	}
	if _, err = c.sendDirectText(first.ConversationID, profile.ID, "fixture", "", false); err == nil {
		t.Fatal("Find device borrowed a send route")
	}
	items, err := c.Store.ChannelTimeline(ctx, first.ConversationID, store.TimelineQuery{})
	if err != nil || len(items) != 0 {
		t.Fatalf("observations or refused sends generated messages: %v %v", items, err)
	}

	call(t, c, "account.remove", map[string]any{"account_id": google.ID})
	if got := finderCall[*finderDeviceView](t, c, "finder.devices.thread", map[string]any{
		"conversation_id": first.ConversationID,
	}); got != nil {
		t.Fatalf("removed Find channel still readable: %+v", got)
	}
	if source, err := c.Store.SourceState(ctx, google.ID, store.FinderDeviceNativeID(google.ID, first.DeviceID)); err != nil || source != "" {
		t.Fatalf("removed account still has saved observations: %v", err)
	}
	if ident, err := c.Store.GetIdentity(ctx, identityID); err != nil || ident == nil {
		t.Fatalf("removing a linked Find device removed the contact card: %v", err)
	}
	if got := read(second); got.IdentityID != second.IdentityID {
		t.Fatal("removing one Find account removed another account's device")
	}
}

func TestFinderStatusHistoryIsBoundedAndSkipsIdenticalStatus(t *testing.T) {
	c, _ := newBareCore(t)
	account := finderCall[store.Account](t, c, "finder.accounts.create", map[string]any{
		"provider": store.GoogleFindHubNetwork, "name": "Test",
	})
	p := map[string]any{"account_id": account.ID, "name": "Fixture", "status": "offline"}
	first := finderCall[finderDeviceView](t, c, "finder.devices.save", p)
	p["device_id"] = first.DeviceID
	for i := range 22 {
		p["status"] = []string{"online", "offline"}[i%2]
		finderCall[finderDeviceView](t, c, "finder.devices.save", p)
	}
	p["name"] = "Renamed"
	got := finderCall[finderDeviceView](t, c, "finder.devices.save", p)
	if got.Status != "offline" || len(got.History) != 20 || got.History[0].Status != "online" || got.History[19].Status != "offline" {
		t.Fatalf("unexpected status history: %+v", got.FinderObservation)
	}
}
