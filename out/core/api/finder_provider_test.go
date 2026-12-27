package api

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"testing"
	"time"

	"most/core/sources/finder"
	"most/core/store"
)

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
		{ID: "pin-one", Name: "Same name", Status: "offline", CanPlaySound: true,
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
	if callErr(c, "finder.devices.save", map[string]any{"account_id": account.ID, "name": "Manual"}) == "" {
		t.Fatal("provider identity accepted a manual write")
	}
	if callErr(c, "finder.devices.play_sound", map[string]any{"conversation_id": result[0].ConversationID}) == "" {
		t.Fatal("provider sound was allowed without foreground and current provider discovery")
	}
}

type finderFixtureSession struct {
	finder.Session
	closed bool
}

func (s *finderFixtureSession) Close() error { s.closed = true; return nil }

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
