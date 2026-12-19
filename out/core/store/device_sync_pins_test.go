package store

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"most/core/pinsync"
)

func TestDeviceChatPinsKeepLocalIntentsAndPeerSnapshotsSeparate(t *testing.T) {
	ctx := t.Context()
	a, b := openTest(t), openTest(t)
	aID, bID := strings.Repeat("a", 64), strings.Repeat("b", 64)
	account := Account{ID: "matrix:@owner:example.test", BridgeID: "matrix", LoginID: "@owner:example.test", Network: "matrix", Kind: "chat"}
	room := "fixture-bound-room"
	trusted := true
	fixture := func(s *Store, local, peer string) string {
		t.Helper()
		if err := s.UpsertAccount(ctx, &account); err != nil {
			t.Fatal(err)
		}
		conv, _, err := s.EnsureConversation(ctx, room, account.ID, "group")
		if err != nil {
			t.Fatal(err)
		}
		deviceSyncMessage(t, s, account.ID, conv, "fixture-message", "Synthetic", 42, "", "")
		s.SetDeviceChatPinPolicy(&DeviceChatPinPolicy{
			ExactRoom:  func(c *Conversation, a *Account) bool { return c.NativeID == room && a.ID == account.ID },
			Authorized: func(device, from string) bool { return trusted && device == local && from == peer },
		})
		return ConversationThreadID(conv)
	}
	aThread := fixture(a, aID, bID)
	if err := b.UpsertAccount(ctx, &account); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.EnsureConversation(ctx, "fixture-unrelated-room", account.ID, "group"); err != nil {
		t.Fatal(err)
	}
	bThread := fixture(b, bID, aID)
	if aThread == bThread {
		t.Fatal("fixture must have different local row IDs")
	}

	assertPin := func(s *Store, thread string, expected bool) {
		t.Helper()
		got, err := s.GetThread(ctx, thread)
		if err != nil || got == nil || got.Pinned != expected {
			t.Fatalf("pin in hub = %+v, %v; wanted %t", got, err, expected)
		}
	}
	export := func(s *Store, local, peer string) pinsync.Snapshot {
		t.Helper()
		snapshot, err := s.ExportDeviceChatPins(ctx, local, peer)
		if err != nil {
			t.Fatal(err)
		}
		return snapshot
	}
	apply := func(s *Store, local, peer string, snapshot pinsync.Snapshot, wantChanged bool) {
		t.Helper()
		changed, err := s.ApplyDeviceChatPins(ctx, local, peer, snapshot)
		if err != nil || changed != wantChanged {
			t.Fatalf("apply changed=%t, %v", changed, err)
		}
	}
	set := func(s *Store, thread string, pinned bool) {
		t.Helper()
		ok, err := s.SetDeviceChatPin(ctx, GlobalProfile, thread, pinned)
		if err != nil || !ok {
			t.Fatalf("could not record explicit pin: %t, %v", ok, err)
		}
	}

	if err := a.PinThread(ctx, aThread); err != nil {
		t.Fatal(err)
	}
	legacy := export(a, aID, bID)
	if len(legacy.Pins) != 0 {
		t.Fatal("inherited pin was exported as manual intent")
	}

	set(a, aThread, true)
	pinned := export(a, aID, bID)
	wire, err := pinned.Encode()
	if err != nil || pinned.Revision <= legacy.Revision || len(pinned.Pins) != 1 ||
		bytes.Contains(wire, []byte(account.ID)) || bytes.Contains(wire, []byte(room)) ||
		pinned.Pins[0].Key != pinsync.Key(bID, aID, account.ID, room) {
		t.Fatalf("unexpected pin projection: %v", err)
	}
	apply(b, bID, aID, pinned, true)
	assertPin(b, bThread, true)
	trusted = false
	assertPin(b, bThread, false)
	trusted = true
	if result := export(b, bID, aID); len(result.Pins) != 0 {
		t.Fatal("peer projection was echoed")
	}

	set(b, bThread, false)
	unpinned := export(b, bID, aID)
	if len(unpinned.Pins) != 1 || unpinned.Pins[0].Pinned || unpinned.Pins[0].Clock <= pinned.Pins[0].Clock {
		t.Fatal("explicit unpin did not supersede observed remote pin")
	}
	apply(a, aID, bID, unpinned, true)
	assertPin(a, aThread, false)
	set(a, aThread, true)
	newer := export(a, aID, bID)
	apply(b, bID, aID, newer, true)
	apply(b, bID, aID, pinned, false)
	apply(b, bID, aID, newer, false)
	assertPin(b, bThread, true)
	conflict := newer
	conflict.Pins = []pinsync.Pin{{Key: newer.Pins[0].Key, Clock: newer.Pins[0].Clock, Pinned: false}}
	if changed, err := b.ApplyDeviceChatPins(ctx, bID, aID, conflict); changed || !errors.Is(err, pinsync.ErrInvalid) {
		t.Fatal("conflicting replay changed applied pins")
	}
	conflict.Generation = strings.Repeat("e", 32)
	if changed, err := b.ApplyDeviceChatPins(ctx, bID, aID, conflict); changed || !errors.Is(err, pinsync.ErrReset) {
		t.Fatal("sender reset changed applied pins")
	}
	profile, err := a.CreateProfile(ctx, "Fixture restricted", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetAccountMember(ctx, profile.ID, account.ID, true); err != nil {
		t.Fatal(err)
	}
	withdrawal := export(a, aID, bID)
	if len(withdrawal.Pins) != 0 || withdrawal.Revision <= newer.Revision {
		t.Fatal("profile move did not withdraw the pin")
	}
	apply(b, bID, aID, withdrawal, true)
	assertPin(b, bThread, false)
}

func TestDeviceChatPinMergeOrderAndPairKeys(t *testing.T) {
	account, room := "network:source", "room"
	a, b, c := "aa", "bb", "cc"
	if pinsync.Key(a, b, account, room) != pinsync.Key(b, a, account, room) ||
		pinsync.Key(a, b, account, room) == pinsync.Key(a, c, account, room) ||
		pinsync.Key(a, b, account, room) == pinsync.Key(a, b, "network:other", room) {
		t.Fatal("verified channel key lost its pair or account")
	}
	pin := pinsync.Pin{Clock: 42, Pinned: true}
	unpin := pinsync.Pin{Clock: 42}
	if !unpin.Wins(pin) || pin.Wins(unpin) || !(pinsync.Pin{Clock: 43, Pinned: true}).Wins(unpin) {
		t.Fatal("pin conflict order changed")
	}
}
