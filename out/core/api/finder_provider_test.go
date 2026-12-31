package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"

	"most/core/secrets"
	"most/core/sources/finder"
	"most/core/store"
)

func TestFinderRefreshDistinguishesMissingAndUnreadableSavedSessions(t *testing.T) {
	for _, tc := range []struct {
		name  string
		bad   bool
		stage string
		kind  string
		state string
		err   error
	}{
		{"missing credential", false, "saved_session_missing", "authentication-required", "BAD_CREDENTIALS", finder.ErrSignIn},
		{"unreadable credential store", true, "saved_session_read", "unavailable", "CONNECTED", finder.ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newBareCore(t)
			path := filepath.Join(t.TempDir(), "finder-credentials.json")
			s, err := secrets.NewFileStore(path)
			if err != nil {
				t.Fatal(err)
			}
			const damaged = "fixture private data unavailable"
			if tc.bad {
				if err := os.WriteFile(path, []byte(damaged), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			c.secrets = s
			c.github.mu.Lock()
			c.github.foreground = true
			c.github.mu.Unlock()
			id := finder.AccountID(store.AppleFindMyNetwork, "fixture-owner")
			if err := c.Store.UpsertAccount(c.ctx, &store.Account{
				ID: id, LoginID: id, Network: store.AppleFindMyNetwork, Kind: store.FinderAccountKind, State: "CONNECTED",
			}); err != nil {
				t.Fatal(err)
			}

			_, err = c.refreshFinder(c.ctx, id)
			if !errors.Is(err, tc.err) {
				t.Fatalf("refresh error = %v, want %v", err, tc.err)
			}
			account, err := c.Store.GetAccount(c.ctx, id)
			if err != nil || account == nil || account.State != tc.state {
				t.Fatalf("expected %s after %s, read error: %v", tc.state, tc.stage, err)
			}
			var persisted finderRefreshState
			found, err := c.Store.SourceStateJSON(c.ctx, id, "provider.refresh", &persisted)
			want := finderRefreshDiagnostic{Stage: tc.stage, Kind: tc.kind}
			if err != nil || !found || persisted.LastFailure == nil || *persisted.LastFailure != want || persisted.Failures != 1 {
				t.Fatalf("refresh diagnosis = %+v, expected fixed stage/class, read error: %v", persisted.LastFailure, err)
			}
			if tc.bad {
				after, err := os.ReadFile(path)
				if err != nil || string(after) != damaged {
					t.Fatal("the unreadable credential store was modified")
				}
			}
		})
	}
}

func TestProviderFinderAppleVerificationForm(t *testing.T) {
	options := []string{"Text a code to trusted phone 1 ending in 0101", "Text a code to trusted phone 2 ending in 0102"}
	step := appleFinderStep(&finder.AppleVerificationPrompt{Options: options}, "")
	if step.StepID != "most.applefindmy.method" || step.Type != bridgev2.LoginStepTypeUserInput || len(step.UserInputParams.Fields) != 1 {
		t.Fatalf("unexpected Apple delivery form: %+v", step)
	}
	field := step.UserInputParams.Fields[0]
	if field.ID != "method" || field.Type != bridgev2.LoginInputFieldTypeSelect || field.DefaultValue != "" ||
		len(field.Options) != 2 || field.Options[1] != options[1] {
		t.Fatalf("Apple delivery needs an explicit choice of a masked option: %+v", field)
	}
	step = appleFinderStep(&finder.AppleVerificationPrompt{TextCodeRequested: true}, "")
	if step.StepID != "most.applefindmy.code" || !strings.Contains(step.Instructions, "when it arrives") ||
		step.UserInputParams.Fields[0].Type != bridgev2.LoginInputFieldType2FACode {
		t.Fatalf("unexpected Apple SMS code form: %+v", step)
	}
	step = appleFinderStep(&finder.AppleVerificationPrompt{TrustedDevicePromptRequested: true}, "")
	if step.StepID != "most.applefindmy.code" || !strings.Contains(step.Instructions, "Check your trusted Apple devices") ||
		strings.Contains(step.Instructions, "text request") ||
		step.UserInputParams.Fields[0].Type != bridgev2.LoginInputFieldTypePassword {
		t.Fatalf("unexpected Apple trusted-device prompt code form: %+v", step)
	}
	step = appleFinderStep(&finder.AppleVerificationPrompt{}, "")
	if step.StepID != "most.applefindmy.code" || !strings.Contains(step.Instructions, "If you have") ||
		!strings.Contains(step.Instructions, "icloud.com/find") ||
		step.UserInputParams.Fields[0].Type != bridgev2.LoginInputFieldTypePassword {
		t.Fatalf("unexpected Apple trusted-device form: %+v", step)
	}
}

func TestProviderFinderRejectsStaleAppleVerificationStep(t *testing.T) {
	options := []string{"Text a code to trusted phone 1 ending in 0101"}
	previous := appleFinderStep(&finder.AppleVerificationPrompt{Options: options}, "")
	current := appleFinderStep(&finder.AppleVerificationPrompt{Options: options, OptionRevision: 1}, "")
	core := &Core{logins: map[string]*loginSession{
		"fixture": {network: store.AppleFindMyNetwork, ctx: t.Context(), step: current},
	}}
	for _, stale := range []string{previous.StepID, ""} {
		if _, err := core.loginSubmit("fixture", stale, map[string]string{"method": options[0]}); err == nil ||
			!strings.Contains(err.Error(), "not current") {
			t.Fatalf("stale or unbound login input reached Apple: %v", err)
		}
	}
}

func TestProviderFinderProjectionKeepsManualRecordsAndExactKeys(t *testing.T) {
	c, _ := newBareCore(t)
	account := &store.Account{
		Network: store.AppleFindMyNetwork, Kind: store.FinderAccountKind, State: "CONNECTED",
		ID: finder.AccountID(store.AppleFindMyNetwork, "fixture-account"),
	}
	account.LoginID = account.ID
	if err := c.Store.UpsertAccount(c.ctx, account); err != nil {
		t.Fatal(err)
	}
	d := []finder.Device{
		{ID: "pin-one", Name: "Same name", Status: "offline", CanPlaySound: true, AccountOwned: true,
			LastSeen: c.now().Add(-time.Hour), Position: &finder.Position{Lat: 45.4, Lng: -75.6}},
		{ID: "pin-two", Name: "Same name", Status: "unknown"},
	}
	if _, err := c.projectFinderDevices(c.ctx, account, d); err != nil {
		t.Fatal(err)
	}
	result, err := c.Store.FinderDevices(c.ctx, account.ID, 0, 0)
	if err != nil || len(result) != 2 || result[0].DeviceID == result[1].DeviceID ||
		result[0].IdentityID == result[1].IdentityID || result[0].Source != "provider" {
		t.Fatalf("unexpected provider device keys: %+v, %v", result, err)
	}
	const avatar = "mxc://most.local/fixture-device-avatar"
	if _, err = c.Store.DB.ExecContext(c.ctx, "UPDATE most_identity SET avatar = ? WHERE id = ?", avatar, result[0].IdentityID); err != nil {
		t.Fatal(err)
	}
	result, err = c.Store.FinderDevices(c.ctx, account.ID, 0, 0)
	if err != nil || len(result) != 2 || result[0].Avatar != avatar || result[1].Avatar != "" {
		t.Fatalf("saved artwork must stay with the exact device identity: %+v, %v", result, err)
	}
	if callErr(c, "finder.devices.save", map[string]any{"account_id": account.ID, "name": "Manual"}) == "" {
		t.Fatal("provider identity accepted a manual write")
	}
	if callErr(c, "finder.devices.play_sound", map[string]any{"conversation_id": result[0].ConversationID}) == "" {
		t.Fatal("provider sound was allowed without foreground and current provider discovery")
	}
	var owned []string
	if _, err := c.Store.SourceStateJSON(c.ctx, account.ID, store.AppleFinderOwnedDevicesState, &owned); err != nil ||
		len(owned) != 1 || owned[0] != finder.DeviceID("pin-one") {
		t.Fatalf("persisted ownership did not match the exact verified roster: %+v, %v", owned, err)
	}
	if _, err := c.projectFinderDevices(c.ctx, account, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Store.SourceStateJSON(c.ctx, account.ID, store.AppleFinderOwnedDevicesState, &owned); err != nil ||
		len(owned) != 0 {
		t.Fatalf("a device missing from the latest roster retained ownership evidence: %+v, %v", owned, err)
	}
}

func TestProviderFinderRetainsExactLastPositionAcrossIncompleteRefreshes(t *testing.T) {
	start := time.Date(2026, time.January, 2, 15, 0, 0, 0, time.UTC)
	clock := newTestClock(start)
	c, _ := newBareCoreWith(t, clock.Now, time.UTC)
	id := finder.AccountID(store.AppleFindMyNetwork, "fixture-retention")
	account := &store.Account{ID: id, LoginID: id, Network: store.AppleFindMyNetwork,
		Kind: store.FinderAccountKind, State: "CONNECTED"}
	if err := c.Store.UpsertAccount(c.ctx, account); err != nil {
		t.Fatal(err)
	}
	project := func(device finder.Device) *finderDeviceView {
		t.Helper()
		if _, err := c.projectFinderDevices(c.ctx, account, []finder.Device{device}); err != nil {
			t.Fatal(err)
		}
		devices, err := listFinderDevices(c.ctx, c.Store, finderScope{AccountID: id})
		if err != nil || len(devices) != 1 {
			t.Fatalf("expected the same device channel: %v", err)
		}
		return devices[0]
	}

	device := finder.Device{ID: "fixture-phone", Name: "Fixture mobile", ModelName: "iPhone", DeviceType: "iPhone", LastSeen: start,
		Status: "unknown", FamilyShared: true, Position: &finder.Position{Lat: 45, Lng: -75, Current: true}}
	original := project(device)
	if original.Location == nil || original.Location.ObservedAt != start.UnixMilli() ||
		original.Location.ReceivedAt != start.UnixMilli() || original.ModelName != "iPhone" || original.DeviceType != "iPhone" ||
		original.Relationship != "family_shared" || original.InMyProfile {
		t.Fatalf("unexpected initial observation: %+v", original.Location)
	}

	clock.Advance(10 * time.Minute)
	device.Status, device.LastSeen, device.Position, device.ModelName, device.DeviceType = "offline", time.Time{}, nil, "", ""
	retained := project(device)
	if retained.Location == nil || retained.Location.ObservedAt != start.UnixMilli() ||
		retained.Location.ReceivedAt != start.UnixMilli() || !retained.Location.Current || retained.LastSeenAt != 0 ||
		retained.ModelName != "iPhone" || retained.DeviceType != "iPhone" || retained.ConversationID != original.ConversationID {
		t.Fatalf("an incomplete refresh erased, renewed, or reassigned the position: %+v", retained.Location)
	}

	device.LastSeen, device.Position = start.Add(-time.Minute), &finder.Position{Lat: 46, Lng: -74}
	if older := project(device); older.Location == nil || *older.Location != *retained.Location ||
		older.LastSeenAt != start.Add(-time.Minute).UnixMilli() || len(older.History) != 1 || older.History[0].Status != "unknown" {
		t.Fatalf("an older point replaced the saved position or an unchanged status grew the timeline: %+v", older)
	}

	device.Status, device.LastSeen, device.Position = "online", clock.Now(), &finder.Position{Lat: 46, Lng: -74, Current: true}
	moved := project(device)
	if moved.Location == nil || moved.Location.Lat != 46 || moved.Location.ObservedAt != clock.Now().UnixMilli() ||
		moved.ConversationID != original.ConversationID {
		t.Fatalf("the newer point did not move the same device: %+v", moved.Location)
	}
	clock.Advance(15 * time.Minute)
	if repeated := project(device); repeated.Location == nil || *repeated.Location != *moved.Location {
		t.Fatalf("rereading the same report renewed it: %+v", repeated.Location)
	}

	// Repeated timestamps and coordinates identify the exact same Apple report.
	device.LastSeen, device.Position = clock.Now(), &finder.Position{Lat: 46, Lng: -74, Current: false}
	stale := project(device)
	clock.Advance(time.Minute)
	device.Position.Current = true
	if sparse := project(device); sparse.Location == nil || sparse.Location.Current || *sparse.Location != *stale.Location {
		t.Fatalf("a sparse reread restored a saved-only report: %+v", sparse.Location)
	}
	device.LastSeen = clock.Now()
	moved = project(device)
	if moved.Location == nil || !moved.Location.Current || moved.Location.ObservedAt != clock.Now().UnixMilli() {
		t.Fatalf("a new exact-device report did not restore the position: %+v", moved.Location)
	}

	clock.Advance(48 * time.Hour)
	device.LastSeen, device.Position = time.Time{}, &finder.Position{Lat: 47, Lng: -73}
	if undated := project(device); undated.Location == nil || *undated.Location != *moved.Location {
		t.Fatalf("an undated point replaced the known report after two days: %+v", undated.Location)
	}
	if _, err := c.projectFinderDevices(c.ctx, account, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := listFinderDevices(c.ctx, c.Store, finderScope{AccountID: id})
	if err != nil || len(rows) != 1 || rows[0].Location == nil || *rows[0].Location != *moved.Location {
		t.Fatal("an incomplete roster erased the saved point")
	}

	device.LocationDisabled, device.Position = true, nil
	if disabled := project(device); disabled.Location != nil {
		t.Fatal("explicitly disabled location access retained the point")
	}
	device.LocationDisabled = false
	if partial := project(device); partial.Location != nil || !partial.LocationDisabled {
		t.Fatal("a partial reply withdrew explicit location-disable evidence")
	}
	device.LastSeen, device.Position = time.Time{}, &finder.Position{Lat: 47, Lng: -73}
	undated := project(device)
	if undated.Location == nil || undated.Location.ObservedAt != 0 || undated.Location.ReceivedAt != clock.Now().UnixMilli() {
		t.Fatalf("an undated point was given a provider report time: %+v", undated.Location)
	}
	clock.Advance(15 * time.Minute)
	if repeated := project(device); repeated.Location == nil || *repeated.Location != *undated.Location {
		t.Fatalf("rereading the same undated point renewed it: %+v", repeated.Location)
	}
}

func TestProviderFinderRelationshipIsPerAccountObservation(t *testing.T) {
	c, _ := newBareCore(t)
	device := finder.Device{ID: "fixture-shared-laptop", Name: "A laptop", CanPlaySound: true}
	read := func(accountName string, accountOwned, familyShared bool) *store.FinderDevice {
		t.Helper()
		id := finder.AccountID(store.AppleFindMyNetwork, accountName)
		account := &store.Account{
			ID: id, LoginID: id, Network: store.AppleFindMyNetwork, Kind: store.FinderAccountKind, State: "CONNECTED",
		}
		if err := c.Store.UpsertAccount(c.ctx, account); err != nil {
			t.Fatal(err)
		}
		device.AccountOwned, device.FamilyShared = accountOwned, familyShared
		roster, err := c.projectFinderDevices(c.ctx, account, []finder.Device{device})
		if err != nil || roster[finder.DeviceID(device.ID)].CanPlaySound != accountOwned {
			t.Fatalf("unexpected sound eligibility: %v", err)
		}
		var owned []string
		if _, err = c.Store.SourceStateJSON(c.ctx, id, store.AppleFinderOwnedDevicesState, &owned); err != nil ||
			(len(owned) == 1) != accountOwned {
			t.Fatalf("ownership evidence escaped the observed account: %v", err)
		}
		rows, err := c.Store.FinderDevices(c.ctx, id, 0, 0)
		if err != nil || len(rows) != 1 {
			t.Fatalf("expected exactly one account observation: %v", err)
		}
		return rows[0]
	}
	owned := read("fixture-owner", true, false)
	shared := read("fixture-family", false, true)
	if owned.DeviceID != shared.DeviceID || owned.AccountID == shared.AccountID || owned.IdentityID == shared.IdentityID ||
		owned.ConversationID == shared.ConversationID || owned.Relationship != "owned" || shared.Relationship != "family_shared" {
		t.Fatal("the same physical device must retain independent exact account observations")
	}
}

func TestProviderFinderConflictingRosterWithdrawsRelationshipBeforePersisting(t *testing.T) {
	owned := finder.Device{ID: "fixture-laptop", Name: "Laptop", AccountOwned: true, CanPlaySound: true}
	shared := finder.Device{ID: owned.ID, Name: owned.Name, FamilyShared: true, CanPlaySound: true}
	for _, ordering := range []struct {
		name string
		rows []finder.Device
	}{
		{"owned then shared", []finder.Device{owned, shared}},
		{"shared then owned", []finder.Device{shared, owned}},
	} {
		t.Run(ordering.name, func(t *testing.T) {
			c, _ := newBareCore(t)
			saveAccount := func(subject string) *store.Account {
				t.Helper()
				id := finder.AccountID(store.AppleFindMyNetwork, subject)
				account := &store.Account{ID: id, LoginID: id, Network: store.AppleFindMyNetwork,
					Kind: store.FinderAccountKind, State: "CONNECTED"}
				if err := c.Store.UpsertAccount(c.ctx, account); err != nil {
					t.Fatal(err)
				}
				if _, err := c.projectFinderDevices(c.ctx, account, []finder.Device{owned}); err != nil {
					t.Fatal(err)
				}
				return account
			}
			account := saveAccount("fixture-owner")
			other := saveAccount("fixture-other")
			roster, err := c.projectFinderDevices(c.ctx, account, ordering.rows)
			if err != nil {
				t.Fatal(err)
			}
			got := roster[finder.DeviceID(owned.ID)]
			if len(roster) != 1 || got.AccountOwned || got.FamilyShared || got.CanPlaySound {
				t.Fatal("conflicting copies retained an ownership or sound capability")
			}
			rows, err := c.Store.FinderDevices(c.ctx, account.ID, 0, 0)
			if err != nil || len(rows) != 1 || rows[0].Relationship != "" || rows[0].InMyProfile {
				t.Fatalf("conflicting copies retained a confirmed stored observation: %v", err)
			}
			var ownership []string
			if _, err := c.Store.SourceStateJSON(c.ctx, account.ID, store.AppleFinderOwnedDevicesState, &ownership); err != nil || len(ownership) != 0 {
				t.Fatalf("conflicting copies retained ownership for automatic grouping or suggestions: %v", err)
			}
			unrelated, err := c.Store.FinderDevices(c.ctx, other.ID, 0, 0)
			if err != nil || len(unrelated) != 1 || unrelated[0].Relationship != "owned" || unrelated[0].ConversationID == rows[0].ConversationID {
				t.Fatalf("an independent account observation was changed: %v", err)
			}
		})
	}
}

type finderFixtureSession struct {
	finder.Session
	closed bool
}

func (s *finderFixtureSession) Close() error { s.closed = true; return nil }

type finderRefreshFixture struct {
	finderFixtureSession
	read func(context.Context) ([]finder.Device, error)
}

func (s *finderRefreshFixture) Refresh(ctx context.Context) ([]finder.Device, error) {
	return s.read(ctx)
}

func (*finderRefreshFixture) Credentials() ([]byte, error) { return []byte("fixture-session"), nil }

func TestFinderRefreshCancellationReservesOnlyDispatchedRequests(t *testing.T) {
	for _, test := range []struct {
		name                         string
		dispatched, providerDeadline bool
	}{
		{"before dispatch", false, false},
		{"after dispatch", true, false},
		{"after dispatch with provider advice", true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, _ := newBareCore(t)
			c.github.mu.Lock()
			c.github.foreground = true
			c.github.mu.Unlock()
			id := finder.AccountID(store.AppleFindMyNetwork, "fixture-owner")
			if err := c.Store.UpsertAccount(c.ctx, &store.Account{
				ID: id, LoginID: id, Network: store.AppleFindMyNetwork, Kind: store.FinderAccountKind, State: "CONNECTED",
			}); err != nil {
				t.Fatal(err)
			}
			foreground, cancel := context.WithCancel(c.ctx)
			defer cancel()
			connection := c.finderConnection(id)
			connection.epoch = foreground
			dueCalls := 0
			deadline := c.now().Add(9 * time.Hour)
			connection.session = &finderRefreshFixture{read: func(ctx context.Context) ([]finder.Device, error) {
				dueCalls++
				if !test.dispatched {
					cancel()
					return nil, finder.BeforeRefreshRequest(ctx)
				}
				if err := finder.BeforeRefreshRequest(ctx); err != nil {
					t.Fatal(err)
				}
				cancel()
				if test.providerDeadline {
					return nil, &finder.RetryAfter{At: deadline}
				}
				return nil, ctx.Err()
			}}
			started := c.now()
			_, err := c.refreshFinder(foreground, id)
			if !errors.Is(err, context.Canceled) || dueCalls != 1 {
				t.Fatalf("scheduled check: %d reads, %v", dueCalls, err)
			}
			var state finderRefreshState
			saved, err := c.Store.SourceStateJSON(c.ctx, id, "provider.refresh", &state)
			if err != nil || saved != test.dispatched {
				t.Fatalf("unexpected durable reservation: saved=%t, err=%v", saved, err)
			}
			if test.dispatched {
				if test.providerDeadline && (state.Next != deadline.UnixMilli() || state.WaitReason != "retry_after") {
					t.Fatal("foreground cancellation lost the provider deadline")
				}
				if state.Next < started.Add(finderRefreshInterval).UnixMilli() {
					t.Fatal("foreground cancellation refunded a dispatched request")
				}
				state, err = c.refreshFinder(c.ctx, id)
				if err != nil || state.Refreshed || dueCalls != 1 {
					t.Fatalf("reopened app bypassed the reservation: %d reads, %v", dueCalls, err)
				}
			}
		})
	}
}

func TestFinderOrdinaryBackoffCapsAtAnHourAndHonorsProviderRetryAfter(t *testing.T) {
	now := time.Unix(1790000000, 0)
	var state finderRefreshState
	for _, delay := range []time.Duration{15 * time.Minute, 30 * time.Minute, time.Hour, time.Hour} {
		state.deferCheck(now.Add(finderRefreshInterval).UnixMilli(), "interval")
		state.backoff(now)
		if state.Next != now.Add(delay).UnixMilli() || state.WaitReason != "backoff" {
			t.Fatalf("ordinary delay does not match %v: %+v", delay, state)
		}
		now = now.Add(delay)
	}
	state.backoff(now)
	deadline := now.Add(10 * time.Hour)
	if !state.providerWait(&finder.RetryAfter{At: deadline}) || state.Next != deadline.UnixMilli() || state.WaitReason != "retry_after" {
		t.Fatalf("provider deadline was capped: %+v", state)
	}
	state.backoff(now.Add(5 * time.Minute))
	state.providerWait(&finder.RetryAfter{At: now.Add(15 * time.Minute), Fallback: true})
	if state.Next != deadline.UnixMilli() || state.WaitReason != "retry_after" {
		t.Fatalf("local policy shortened provider advice: %+v", state)
	}
}

func TestFinderShorterProviderWaitIsRecordedIndependently(t *testing.T) {
	now := time.Unix(1790000000, 0)
	local := now.Add(time.Hour).UnixMilli()
	provider := now.Add(15 * time.Minute)
	state := finderRefreshState{Next: local, WaitReason: "backoff"}
	if !state.providerWait(&finder.RetryAfter{At: provider}) || state.Next != local ||
		state.WaitReason != "backoff" || state.ProviderWaitUntil != provider.UnixMilli() {
		t.Fatalf("a longer local wait hid the independent provider deadline: %+v", state)
	}
}

func TestFinderRefreshHonorsAnAmbiguousLegacyDeadline(t *testing.T) {
	clock := newTestClock(time.Unix(1790000000, 0))
	c, _ := newBareCoreWith(t, clock.Now, time.UTC)
	c.github.mu.Lock()
	c.github.foreground = true
	c.github.mu.Unlock()
	ctx := c.ctx
	id := finder.AccountID(store.AppleFindMyNetwork, "fixture-owner")
	if err := c.Store.UpsertAccount(ctx, &store.Account{
		ID: id, LoginID: id, Network: store.AppleFindMyNetwork, Kind: store.FinderAccountKind, State: "CONNECTED",
	}); err != nil {
		t.Fatal(err)
	}
	deadline := clock.Now().Add(8 * time.Hour)
	if err := c.Store.SetSourceStateJSON(ctx, id, "provider.refresh", finderRefreshState{
		Next: deadline.UnixMilli(), Failures: 6, LastFailure: &finderRefreshDiagnostic{Stage: "renew", Kind: "unavailable", Status: 421},
	}); err != nil {
		t.Fatal(err)
	}
	reads := 0
	connection := c.finderConnection(id)
	connection.epoch = ctx
	connection.session = &finderRefreshFixture{read: func(request context.Context) ([]finder.Device, error) {
		reads++
		if err := finder.BeforeRefreshRequest(request); err != nil {
			t.Fatal(err)
		}
		return nil, finder.ErrUnavailable
	}}
	state, err := c.refreshFinder(ctx, id)
	if err != nil || reads != 0 || state.Next != deadline.UnixMilli() || state.WaitReason != "" {
		t.Fatalf("old wait was silently shortened or attributed: %+v, %v", state, err)
	}
	clock.Advance(8 * time.Hour)
	state, err = c.refreshFinder(ctx, id)
	if !errors.Is(err, finder.ErrUnavailable) || reads != 1 || state.Next != deadline.Add(time.Hour).UnixMilli() || state.WaitReason != "backoff" {
		t.Fatalf("new ordinary failure kept the old cap: %+v, %v", state, err)
	}
}

func TestFinderRefreshStatusIsLocalAndProfileScoped(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	id := finder.AccountID(store.AppleFindMyNetwork, "fixture-owner")
	account := &store.Account{
		ID: id, LoginID: id, Network: store.AppleFindMyNetwork, Kind: store.FinderAccountKind, State: "CONNECTED",
	}
	if err := c.Store.UpsertAccount(ctx, account); err != nil {
		t.Fatal(err)
	}
	successAt := c.now().UnixMilli()
	diagnostic := finderRefreshDiagnostic{Stage: "refresh", Kind: "rate-limited", Status: 429}
	next := c.now().Add(finderRefreshInterval).UnixMilli()
	if err := c.Store.SetSourceStateJSON(ctx, id, "provider.refresh", finderRefreshState{
		Next: next, LastSuccessAt: successAt, LastFailure: &diagnostic,
	}); err != nil {
		t.Fatal(err)
	}
	narrow, err := c.Store.CreateProfile(ctx, "Limited test profile", "", "")
	if err != nil {
		t.Fatal(err)
	}
	read := func(profile string) (any, error) {
		params, err := json.Marshal(finderScope{AccountID: id, ProfileID: profile})
		if err != nil {
			t.Fatal(err)
		}
		return c.handleConnectedFinder(ctx, "finder.accounts.refresh_status", params)
	}
	if result, err := read(narrow.ID); result != nil || !errors.Is(err, store.ErrFinderDeviceMissing) {
		t.Fatalf("status revealed a different profile's account: %v", err)
	}
	result, err := read("")
	state, ok := result.(finderRefreshState)
	if err != nil || !ok || state.Refreshed || state.Next != next || state.LastSuccessAt != successAt ||
		state.LastFailure == nil || *state.LastFailure != diagnostic {
		t.Fatalf("could not read the saved schedule while closed: %v", err)
	}
	if err := c.Store.SetAccountMember(ctx, narrow.ID, id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.projectFinderDevices(ctx, account, []finder.Device{
		{ID: "fixture-private-tablet", Name: "Fixture tablet", Position: &finder.Position{Lat: 40, Lng: -70}},
	}); err != nil {
		t.Fatal(err)
	}
	scope := finderScope{AccountID: id, ProfileID: narrow.ID}
	devices, err := listFinderDevices(ctx, c.Store, scope)
	if err != nil || len(devices) != 1 || devices[0].Location == nil {
		t.Fatalf("missing synthetic visible device location: %v", err)
	}
	call(t, c, "profiles.exclude", map[string]any{
		"profile_id": narrow.ID, "conversation_id": devices[0].ConversationID, "excluded": true,
	})
	devices, err = listFinderDevices(ctx, c.Store, scope)
	if err != nil || len(devices) != 0 {
		t.Fatalf("excluded conversation exposed a device location: %v", err)
	}
	params, err := json.Marshal(scope)
	if err != nil {
		t.Fatal(err)
	}
	var status map[string]json.RawMessage
	if err := json.Unmarshal(call(t, c, "finder.accounts.refresh_status", json.RawMessage(params)), &status); err != nil {
		t.Fatal(err)
	}
	if len(status) != 3 || status["next_at"] == nil || status["last_success_at"] == nil || status["last_failure"] == nil {
		t.Fatal("profile-scoped schedule exposed device information or omitted account timing")
	}
}

type finderRenewingFixture struct {
	finderFixtureSession
	replacement *finderRenewingFixture
}

func (*finderRenewingFixture) Refresh(context.Context) ([]finder.Device, error) {
	return nil, finder.ErrSignIn
}

func (s *finderRenewingFixture) Resume(_ context.Context, save finder.SaveRenewedSession) (finder.Session, error) {
	if err := save([]byte("fixture-renewed")); err != nil || s.replacement == nil {
		return nil, finder.ErrUnavailable
	}
	return s.replacement, nil
}

func (*finderRenewingFixture) Devices() ([]finder.Device, error) { return nil, finder.ErrUnavailable }

func (*finderRenewingFixture) Credentials() ([]byte, error) { return []byte("fixture-after-open"), nil }

func TestFinderRefreshPreservesRenewalOnDeviceListFailure(t *testing.T) {
	for _, tc := range []struct {
		name, stage, saved string
		opened             bool
	}{
		{"renewed service unavailable", "renew", "fixture-renewed", false},
		{"opened session snapshot unavailable", "snapshot", "fixture-after-open", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newBareCore(t)
			path, storeKey := filepath.Join(t.TempDir(), "secrets.enc"), make([]byte, 32)
			encrypted, err := secrets.NewEncryptedFileStore(path, storeKey)
			if err != nil {
				t.Fatal(err)
			}
			c.secrets = encrypted
			c.github.mu.Lock()
			c.github.foreground = true
			c.github.mu.Unlock()

			id := finder.AccountID(store.AppleFindMyNetwork, "fixture-owner")
			key := finderSecretKey(id)
			if err := c.secrets.Put(key, "fixture-expired"); err != nil {
				t.Fatal(err)
			}
			if err := c.Store.UpsertAccount(c.ctx, &store.Account{
				ID: id, LoginID: id, Network: store.AppleFindMyNetwork, Kind: store.FinderAccountKind, State: "CONNECTED",
			}); err != nil {
				t.Fatal(err)
			}
			original := &finderRenewingFixture{}
			if tc.opened {
				original.replacement = &finderRenewingFixture{}
			}
			connection := c.finderConnection(id)
			connection.epoch, connection.session = c.ctx, original
			state, err := c.refreshFinder(c.ctx, id)
			if !errors.Is(err, finder.ErrUnavailable) || state.Failures != 1 || state.Refreshed || state.LastFailure == nil ||
				state.LastFailure.Stage != tc.stage || state.Next <= c.now().UnixMilli() {
				t.Fatalf("device-list failure bypassed the usual refresh backoff: %v", err)
			}
			account, err := c.Store.GetAccount(c.ctx, id)
			if err != nil || account == nil || account.State != "CONNECTED" || !original.closed ||
				(tc.opened && !original.replacement.closed) || connection.session != nil || connection.roster.Load() != nil {
				t.Fatal("device-list failure signed out the account or kept an unusable session")
			}
			reopened, err := secrets.NewEncryptedFileStore(path, storeKey)
			if err != nil {
				t.Fatal(err)
			}
			if saved, err := reopened.Get(key); err != nil || saved != tc.saved {
				t.Fatalf("next refresh would not find the replacement in the encrypted store: %v", err)
			}
		})
	}
}

func TestProviderFinderClosesOnlyEndedForegroundSessions(t *testing.T) {
	c := &Core{}
	old, cancel := context.WithCancel(t.Context())
	newer, stop := context.WithCancel(t.Context())
	defer stop()
	previous := &finderFixtureSession{}
	current := &finderFixtureSession{}
	first := c.finderConnection("fixture-old")
	first.epoch, first.session = old, previous
	second := c.finderConnection("fixture-current")
	second.epoch, second.session = newer, current
	cancel()
	c.closeFinderEpoch(old)
	if !previous.closed || first.session != nil || current.closed || second.session != current {
		t.Fatal("foreground cleanup missed the old session or closed the newer session")
	}
}

func TestProviderFinderRejectsUnknownRefreshWithoutConnectionState(t *testing.T) {
	c, _ := newBareCore(t)
	c.setAppVisible(true)
	if _, err := c.refreshFinder(c.ctx, "fixture-unknown"); err == nil {
		t.Fatal("refresh accepted an unknown Finder account")
	}
	if len(c.finder.connections) != 0 {
		t.Fatal("unknown account created foreground connection state")
	}
}

func TestProviderFinderSoundThrottlesDeviceAndAccount(t *testing.T) {
	now := time.Unix(1790000000, 0)
	var state finderSoundState
	if err := state.reserve("fixture-phone", now); err != nil {
		t.Fatal(err)
	}
	if state.reserve("fixture-phone", now) == nil {
		t.Fatal("same device bypassed the sound limit")
	}
	for _, device := range []string{"tablet", "desktop", "laptop", "phone", "watch"} {
		if err := state.reserve(device, now); err != nil {
			t.Fatal(err)
		}
	}
	if state.reserve("other device", now) == nil || len(state.Attempts) != finderSoundLimit {
		t.Fatal("account sound limit was not enforced")
	}
	if err := state.reserve("other device", now.Add(time.Hour)); err != nil || len(state.Attempts) != 1 {
		t.Fatalf("expired sound limit: %v", err)
	}
}

type finderSoundFixture struct {
	finderFixtureSession
	call func(context.Context, string) error
}

func (s *finderSoundFixture) PlaySound(ctx context.Context, id string) error {
	return s.call(ctx, id)
}

func TestFinderSoundKeepsProviderDeadlineWhenForegroundCloses(t *testing.T) {
	c, _ := newBareCore(t)
	c.github.mu.Lock()
	c.github.foreground = true
	c.github.mu.Unlock()
	id := finder.AccountID(store.AppleFindMyNetwork, "fixture-owner")
	if err := c.Store.UpsertAccount(c.ctx, &store.Account{
		ID: id, LoginID: id, Network: store.AppleFindMyNetwork, Kind: store.FinderAccountKind, State: "CONNECTED",
	}); err != nil {
		t.Fatal(err)
	}
	foreground, cancel := context.WithCancel(c.ctx)
	defer cancel()
	deadline := c.now().Add(9 * time.Hour)
	retry := &finder.RetryAfter{At: deadline}
	connection := c.finderConnection(id)
	connection.roster.Store(&finderRoster{epoch: foreground, devices: map[string]finder.Device{
		"fixture-key": {ID: "fixture-device", CanPlaySound: true},
	}})
	calls := 0
	connection.session = &finderSoundFixture{call: func(_ context.Context, id string) error {
		calls++
		if id != "fixture-device" {
			t.Fatal("wrong device was addressed")
		}
		cancel()
		return retry
	}}
	_, err := c.playFinderSound(foreground, viewFinderDevice(&store.FinderDevice{AccountID: id, DeviceID: "fixture-key"}))
	if !errors.Is(err, retry) || calls != 1 {
		t.Fatalf("one bounded sound attempt expected: %d, %v", calls, err)
	}
	var refresh finderRefreshState
	if found, err := c.Store.SourceStateJSON(c.ctx, id, "provider.refresh", &refresh); err != nil || !found ||
		refresh.Next != deadline.UnixMilli() || refresh.WaitReason != "retry_after" {
		t.Fatalf("foreground stop lost provider advice for checking: %+v, %v", refresh, err)
	}
	var sound finderSoundState
	if found, err := c.Store.SourceStateJSON(c.ctx, id, "provider.sound", &sound); err != nil || !found || sound.RetryAt != deadline.UnixMilli() {
		t.Fatalf("foreground stop lost provider advice for sound: %+v, %v", sound, err)
	}
}

func TestProviderFinderReconnectRequiresExactAccountAndProfile(t *testing.T) {
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	c, err := New(Config{DataDir: t.TempDir(), Networks: []string{"none"}, LogLevel: "warn",
		SecretsKey: base64.StdEncoding.EncodeToString(make([]byte, 32))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)
	ctx := t.Context()
	profile, err := c.Store.CreateProfile(ctx, "First profile", "", "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := c.Store.CreateProfile(ctx, "Second profile", "", "")
	if err != nil {
		t.Fatal(err)
	}
	network := store.AppleFindMyNetwork
	proof := &finder.Verification{AccountID: finder.AccountID(network, "fixture-one"), Credentials: []byte("fixture-old-session")}
	if err = c.saveFinderVerification(ctx, network, profile.ID, "", proof); err != nil {
		t.Fatal(err)
	}
	if err = c.validateAppleFinderReconnect(ctx, proof.AccountID, profile.ID); err != nil {
		t.Fatalf("connected account missing from its originating profile: %v", err)
	}
	if err = c.validateAppleFinderReconnect(ctx, proof.AccountID, other.ID); !errors.Is(err, store.ErrFinderDeviceMissing) {
		t.Fatalf("reconnect admitted outside the account's profile: %v", err)
	}
	wrong := &finder.Verification{AccountID: finder.AccountID(network, "fixture-two"), Credentials: []byte("fixture-other-session")}
	if err = c.saveFinderVerification(ctx, network, profile.ID, proof.AccountID, wrong); !errors.Is(err, errAppleFinderAccountMismatch) {
		t.Fatalf("reconnect admitted the wrong Apple Account: %v", err)
	}
	if account, err := c.Store.GetAccount(ctx, wrong.AccountID); err != nil || account != nil {
		t.Fatalf("reconnect persisted an unexpected account: %v", err)
	}
	proof.Credentials = []byte("fixture-replacement-session")
	if err = c.saveFinderVerification(ctx, network, profile.ID, proof.AccountID, proof); err != nil {
		t.Fatal(err)
	}
	if credential, err := c.secrets.Get(finderSecretKey(proof.AccountID)); err != nil || credential != string(proof.Credentials) {
		t.Fatalf("reconnect did not replace the existing session: %v", err)
	}
	if err = c.Store.DeleteAccountData(ctx, proof.AccountID); err != nil {
		t.Fatal(err)
	}
	if err = c.saveFinderVerification(ctx, network, profile.ID, proof.AccountID, proof); !errors.Is(err, store.ErrFinderDeviceMissing) {
		t.Fatalf("reconnect restored a removed account: %v", err)
	}
}
