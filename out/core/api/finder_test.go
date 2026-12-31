package api

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"most/core/graph"
	"most/core/people"
	"most/core/sources/finder"
	"most/core/store"
)

func TestSelfProfileOmitsExactFinderIdentitiesOutsideTheAccountScope(t *testing.T) {
	const inside, outside = "applefindmy:provider:inside", "applefindmy:provider:outside"
	const device = "provider-fixture-laptop"
	makeChannel := func(id int64, account string) *people.Channel {
		return &people.Channel{Conversation: &store.Conversation{
			ID: id, AccountID: account, Network: store.AppleFindMyNetwork, NativeID: store.FinderDeviceNativeID(account, device),
		}}
	}
	insideChannel, outsideChannel := makeChannel(8, inside), makeChannel(9, outside)
	person := &people.PersonDetail{
		PersonSummary: &people.PersonSummary{
			IsSelf: true, Networks: []string{"gmail", store.AppleFindMyNetwork},
			Identities: []*people.IdentityInfo{
				{ID: 1, Network: "gmail"},
				{ID: 2, Network: store.AppleFindMyNetwork, NativeID: insideChannel.NativeID, Source: store.AppleFinderSelfSource},
				{ID: 3, Network: store.AppleFindMyNetwork, NativeID: outsideChannel.NativeID, Source: store.AppleFinderSelfSource},
			},
		},
		Channels: []*people.Channel{insideChannel, outsideChannel}, SelfMarked: []int64{2, 3}, ReplyConversationID: 9,
	}
	filterSelfFinderIdentities(person, func(account string) bool { return account == inside })
	if len(person.Identities) != 2 || person.Identities[1].ID != 2 || !slices.Equal(person.SelfMarked, []int64{2}) ||
		person.ReplyConversationID != 0 || len(person.Channels) != 1 || person.Channels[0].ID != 8 {
		t.Fatal("another profile's observation of the same hardware must stay hidden")
	}
	filterSelfFinderIdentities(person, func(string) bool { return false })
	if len(person.Identities) != 1 || !slices.Equal(person.Networks, []string{"gmail"}) || len(person.SelfMarked) != 0 {
		t.Fatal("the account's absence must hide its device mark and network label")
	}
}

func finderCall[T any](t *testing.T, c *Core, method string, params any) T {
	t.Helper()
	var result T
	if err := json.Unmarshal(call(t, c, method, params), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func legacyFinderAccount(t *testing.T, c *Core, network, name, profile string) store.Account {
	t.Helper()
	account := store.Account{ID: network + ":" + uuid.NewString(), Network: network,
		Kind: store.FinderAccountKind, State: "LOCAL", RemoteName: name}
	if err := c.Store.UpsertAccount(c.ctx, &account); err != nil {
		t.Fatal(err)
	}
	if profile != "" {
		if err := c.Store.SetAccountMember(c.ctx, profile, account.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	return account
}

func legacyFinderDevice(t *testing.T, c *Core, account store.Account, name, status string, location *store.FinderPosition) finderDeviceView {
	t.Helper()
	device, err := c.Store.SaveFinderDevice(c.ctx, store.FinderDevice{AccountID: account.ID, Provider: account.Network,
		DeviceID: uuid.NewString(), Name: name, FinderObservation: store.FinderObservation{
			FinderStatus: store.FinderStatus{Status: status, RecordedAt: c.now().UnixMilli()}, Location: location}}, true)
	if err != nil {
		t.Fatal(err)
	}
	return *viewFinderDevice(device)
}

func TestFinderMapUsesTheExactContactAndRespectsGraphVisibility(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	if err := c.graph.SetState(ctx, graph.StateOn); err != nil {
		t.Fatal(err)
	}
	profile, err := c.Store.CreateProfile(ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	account := legacyFinderAccount(t, c, store.AppleFindMyNetwork, "Devices", profile.ID)
	device := legacyFinderDevice(t, c, account, "Fixture tablet", "offline", &store.FinderPosition{Lat: 45, Lng: -75})
	if _, err := c.Store.DB.ExecContext(ctx, "UPDATE most_person SET display_name = ?, avatar = ? WHERE id = ?",
		"Alice", "mxc://fixture/avatar", device.PersonID); err != nil {
		t.Fatal(err)
	}
	read := func(profileID string) *finderDeviceView {
		return finderCall[*finderDeviceView](t, c, "finder.devices.thread", map[string]any{
			"conversation_id": device.ConversationID, "profile_id": profileID, "with_map_contact": true,
		})
	}
	got := read(profile.ID)
	if got == nil || got.MapContact == nil || got.MapContact.ID != device.PersonID ||
		got.MapContact.Name != "Alice" || got.MapContact.Avatar != "mxc://fixture/avatar" ||
		got.Name != "Fixture tablet" || got.ConversationID != device.ConversationID {
		t.Fatalf("wrong contact or exact observation: %+v", got)
	}
	if read(store.GlobalProfile) != nil {
		t.Fatal("device passed to a map outside its profile")
	}
	if err := c.graph.HidePerson(ctx, device.PersonID); err != nil {
		t.Fatal(err)
	}
	got = read(profile.ID)
	if got == nil || got.MapContact != nil || got.Location == nil {
		t.Fatal("hiding from Graph must withhold the map contact and retain the exact device observation")
	}
}

func TestAppleFamilyLocationUsesTheReviewedPersonAcrossProfileReads(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	if err := c.graph.SetState(ctx, graph.StateOn); err != nil {
		t.Fatal(err)
	}
	profile, err := c.Store.CreateProfile(ctx, "Shared", "", "")
	if err != nil {
		t.Fatal(err)
	}
	report := c.now().Add(-10 * time.Minute).Truncate(time.Millisecond)
	read := func(profileID string, personID int64) []*finderDeviceView {
		t.Helper()
		return finderCall[[]*finderDeviceView](t, c, "finder.devices.list", map[string]any{
			"profile_id": profileID, "person_id": personID, "with_map_contact": true,
		})
	}
	accounts := []string{finder.AccountID(store.AppleFindMyNetwork, "fixture-shared"), finder.AccountID(store.AppleFindMyNetwork, "fixture-other")}
	for i, id := range accounts {
		account := &store.Account{ID: id, LoginID: id, Network: store.AppleFindMyNetwork, Kind: store.FinderAccountKind, State: "CONNECTED"}
		if err = c.Store.UpsertAccount(ctx, account); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if err = c.Store.SetAccountMember(ctx, profile.ID, id, true); err != nil {
				t.Fatal(err)
			}
		}
		if _, err = c.projectFinderDevices(ctx, account, []finder.Device{{ID: "fixture-device", Name: "Same tablet", Status: "offline",
			FamilyShared: true, LastSeen: report, Position: &finder.Position{Lat: 45, Lng: -75, Current: true}}}); err != nil {
			t.Fatal(err)
		}
	}
	contactID, _, err := c.Store.EnsureIdentity(ctx, "qrcontacts", "fixture-family-contact", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Store.SetIdentityName(ctx, contactID, "Alice Example"); err != nil {
		t.Fatal(err)
	}
	if _, err = people.Resolve(ctx, c.Store, contactID); err != nil {
		t.Fatal(err)
	}
	if _, err = c.people.Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	contact, _, _, err := c.Store.PersonOfIdentity(ctx, contactID)
	if err != nil || contact == 0 {
		t.Fatal("fixture contact unavailable", err)
	}
	before := read(store.EverythingProfile, 0)
	if len(before) != 2 || before[0].PersonID == before[1].PersonID || before[0].ConversationID == before[1].ConversationID {
		t.Fatal("same labels and provider device tokens crossed accounts")
	}
	ids := []int64{contact}
	for _, device := range before {
		if device.PersonID == contact || device.InMyProfile {
			t.Fatal("family roster assumed a contact or self")
		}
		ids = append(ids, device.PersonID)
	}
	merged := finderCall[struct {
		PersonID int64 `json:"person_id"`
	}](t, c, "people.merge", map[string]any{"person_ids": ids}).PersonID
	all := read(store.EverythingProfile, merged)
	visible := read(profile.ID, merged)
	if len(all) != 2 || all[0].ConversationID == all[1].ConversationID || len(visible) != 1 || visible[0].AccountID != accounts[0] {
		t.Fatal("contact merge changed device identity or exposed the other account")
	}
	d := visible[0]
	if d.MapContact == nil || d.MapContact.ID != merged || d.Location == nil || !d.Location.Current ||
		d.Location.ObservedAt != report.UnixMilli() || d.Status != "offline" || d.Relationship != "family_shared" || d.CanPlaySound {
		t.Fatal("fresh family position did not resolve through the exact reviewed person")
	}
	call(t, c, "profiles.exclude", map[string]any{"conversation_id": d.ConversationID, "profile_id": profile.ID, "excluded": true})
	if len(read(profile.ID, merged)) != 0 {
		t.Fatal("excluded device still supplies position")
	}
	call(t, c, "profiles.exclude", map[string]any{"conversation_id": d.ConversationID, "profile_id": profile.ID, "excluded": false})
	call(t, c, "people.split", map[string]any{"person_id": merged, "identity_ids": []int64{d.IdentityID}})
	if len(read(profile.ID, merged)) != 0 {
		t.Fatal("a split device still contributes to its former contact")
	}
	separate := read(profile.ID, 0)
	if len(separate) != 1 || separate[0].ConversationID != d.ConversationID || separate[0].Location == nil {
		t.Fatal("unlinking changed the exact device observation")
	}
}

func TestFinderDevicesKeepExactAccountsAndPersonLinks(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	profile, err := c.Store.CreateProfile(ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	google := legacyFinderAccount(t, c, store.GoogleFindHubNetwork, "Devices", profile.ID)
	apple := legacyFinderAccount(t, c, store.AppleFindMyNetwork, "Devices", "")
	if google.ID == apple.ID || google.State != "LOCAL" || apple.State != "LOCAL" {
		t.Fatalf("saved Find accounts are not distinct and local: %+v %+v", google, apple)
	}
	if callErr(c, "finder.accounts.create", map[string]any{"name": "Placeholder", "provider": store.AppleFindMyNetwork}) == "" {
		t.Fatal("placeholder Find account creation was accepted")
	}
	if callErr(c, "finder.devices.save", map[string]any{"account_id": apple.ID, "name": "New placeholder"}) == "" {
		t.Fatal("placeholder Find device creation was accepted")
	}
	first := legacyFinderDevice(t, c, google, "Alice Example", "offline", &store.FinderPosition{Lat: 0, Lng: 1})
	second := legacyFinderDevice(t, c, apple, "Alice Example", "unknown", nil)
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
		"account_id": apple.ID, "device_id": second.DeviceID, "name": "Broken coordinates", "location": map[string]float64{"lat": 1},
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
	checkFinderRow := func(personID int64, linked bool) {
		t.Helper()
		rows, err := c.Store.ListThreads(ctx, store.HubFilter{
			ProfileID: profile.ID, PersonIDs: []int64{personID}, Networks: []string{google.Network},
		})
		if err != nil || len(rows) != 1 || rows[0].FinderUsesPersonChat != linked || rows[0].ConversationID != first.ConversationID {
			t.Fatalf("Find row should retain the exact source and select its person chat when linked: %+v, %v", rows, err)
		}
	}
	checkFinderRow(read(first).PersonID, false)
	merged := finderCall[struct {
		PersonID int64 `json:"person_id"`
	}](t, c, "people.merge", map[string]any{"person_ids": []int64{contact, read(first).PersonID}})
	checkFinderRow(merged.PersonID, true)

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
	account := legacyFinderAccount(t, c, store.GoogleFindHubNetwork, "Test", "")
	p := map[string]any{"account_id": account.ID, "name": "Fixture", "status": "offline"}
	first := legacyFinderDevice(t, c, account, "Fixture", "offline", nil)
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
