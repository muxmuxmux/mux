package people

import (
	"errors"
	"strings"
	"testing"

	"most/core/contactsync"
	"most/core/store"
)

func (f *fixture) contactSyncDirect(network, nativeID, name string) int64 {
	f.t.Helper()
	id := f.ident(network, nativeID, name)
	account := network + ":fixture-account"
	if err := f.s.UpsertAccount(f.ctx, &store.Account{ID: account, Network: network, Kind: "chat", BridgeID: network, LoginID: "900000000000000000"}); err != nil {
		f.t.Fatal(err)
	}
	conv, _, err := f.s.EnsureConversation(f.ctx, network+":fixture-"+nativeID, account, "dm")
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.s.AddConversationIdentity(f.ctx, conv, id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func TestContactSyncPeerGraphMergeUndoSplitNoEcho(t *testing.T) {
	from, to := newFixture(t), newFixture(t)
	fromID, toID := strings.Repeat("a", 64), strings.Repeat("b", 64)
	a := from.contactSyncDirect("telegram", "74000121", "Alice Telegram")
	b := from.contactSyncDirect("discord", "181111111111111111", "Alice Discord")
	x := to.contactSyncDirect("telegram", "74000121", "Alice Telegram")
	// Same display name, independently sourced identity. Do not match it to the remote decision.
	impostor := to.contactSyncDirect("discord", "181111111111111112", "Alice Discord")
	from.recompute()
	to.recompute()
	if _, err := from.s.SetContactSync(from.ctx, fromID, toID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := to.s.SetContactSync(to.ctx, toID, fromID, true); err != nil {
		t.Fatal(err)
	}
	to.e.ContactSyncAuthorization(func(device, peer string) bool { return device == toID && peer == fromID })
	merge := func() (int64, string) {
		t.Helper()
		person, _, err := from.e.Merge(from.ctx, nil, []int64{a, b})
		if err != nil {
			t.Fatal(err)
		}
		ops, err := from.e.Ops(from.ctx)
		if err != nil || len(ops) == 0 {
			t.Fatalf("source op log has %d entries: %v", len(ops), err)
		}
		return person, ops[len(ops)-1].ID
	}
	pull := func(wantChanged bool) contactsync.Snapshot {
		t.Helper()
		batch, err := from.e.ExportContactSync(from.ctx, fromID, toID)
		if err != nil {
			t.Fatal(err)
		}
		changed, err := to.s.ApplyContactSync(to.ctx, toID, fromID, batch)
		if err != nil || changed != wantChanged {
			t.Fatalf("apply revision %d: changed=%t want %t, %v", batch.Revision, changed, wantChanged, err)
		}
		to.recompute()
		return batch
	}
	_, first := merge()
	initial := pull(true)
	pending, err := to.e.ContactSyncStatus(to.ctx)
	if err != nil || pending[fromID] != 1 || to.personOf(x) == to.personOf(impostor) {
		t.Fatalf("missing identity must hold the decision, pending=%d: %v", pending[fromID], err)
	}
	y := to.contactSyncDirect("discord", "181111111111111111", "Alice Discord")
	to.recompute()
	if to.personOf(x) != to.personOf(y) || to.personOf(x) == to.personOf(impostor) {
		t.Fatal("the accepted peer merge did not use the correct exact refs")
	}
	if same := pull(false); same.Revision != initial.Revision {
		t.Fatal("an unchanged projection advanced revision")
	}
	echo, err := to.e.ExportContactSync(to.ctx, toID, fromID)
	if err != nil || len(echo.Decisions) != 0 {
		t.Fatalf("received decisions echoed: %d, %v", len(echo.Decisions), err)
	}
	if _, err := from.e.UndoOps(from.ctx, []string{first}); err != nil {
		t.Fatal(err)
	}
	if undone := pull(true); len(undone.Decisions) != 0 || to.personOf(x) == to.personOf(y) {
		t.Fatal("complete newer Undo did not undo the peer grouping")
	}
	if changed, err := to.s.ApplyContactSync(to.ctx, toID, fromID, initial); err != nil || changed {
		t.Fatalf("stale replay was accepted: %t, %v", changed, err)
	}
	merged, _ := merge()
	pull(true)
	if to.personOf(x) != to.personOf(y) {
		t.Fatal("new merge did not take effect")
	}
	if _, _, err := from.e.Split(from.ctx, merged, []int64{b}); err != nil {
		t.Fatal(err)
	}
	split := pull(true)
	if len(split.Decisions) != 2 || to.personOf(x) == to.personOf(y) {
		t.Fatal("source split did not take effect through the Graph")
	}
	corrupt := split
	corrupt.Revision++
	corrupt.Decisions = nil
	if changed, err := to.s.ApplyContactSync(to.ctx, toID, fromID, corrupt); changed || !errors.Is(err, contactsync.ErrInvalid) {
		t.Fatalf("incomplete snapshot replaced the verified split: %t, %v", changed, err)
	}
	corrupt = split
	corrupt.Generation = strings.Repeat("c", 32)
	if changed, err := to.s.ApplyContactSync(to.ctx, toID, fromID, corrupt); changed || !errors.Is(err, contactsync.ErrReset) {
		t.Fatalf("stream reset replaced the verified split: %t, %v", changed, err)
	}
	if _, _, err := to.e.Merge(to.ctx, nil, []int64{x, y}); err != nil {
		t.Fatal(err)
	}
	pending, err = to.e.ContactSyncStatus(to.ctx)
	if err != nil || to.personOf(x) != to.personOf(y) || pending[fromID] != 2 {
		t.Fatalf("local conflict was not held as a unit, pending=%d: %v", pending[fromID], err)
	}
}

func TestContactSyncMixedScopeWithdrawsWholeComponent(t *testing.T) {
	f := newFixture(t)
	device, peer := strings.Repeat("a", 64), strings.Repeat("b", 64)
	a := f.contactSyncDirect("telegram", "74000121", "Alice Telegram")
	b := f.contactSyncDirect("discord", "181111111111111111", "Alice Discord")
	private := f.contactSyncDirect("telegram", "74000456", "Private contact")
	if _, err := f.s.SetContactSync(f.ctx, device, peer, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.e.Merge(f.ctx, nil, []int64{a, b}); err != nil {
		t.Fatal(err)
	}
	first, err := f.e.ExportContactSync(f.ctx, device, peer)
	if err != nil || len(first.Decisions) != 1 {
		t.Fatalf("expected one eligible merge: %d, %v", len(first.Decisions), err)
	}
	if _, err := f.s.DB.ExecContext(f.ctx, `INSERT INTO most_person_mark(network,native_id,mark,ts) VALUES('telegram','74000456','hidden',1)`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.e.Merge(f.ctx, nil, []int64{a, private}); err != nil {
		t.Fatal(err)
	}
	next, err := f.e.ExportContactSync(f.ctx, device, peer)
	if err != nil || len(next.Decisions) != 0 || next.Revision <= first.Revision {
		t.Fatalf("a private related decision leaked or kept an unsafe earlier state: %d, %v", len(next.Decisions), err)
	}
}
