package people

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"most/core/contactsync"
	"most/core/store"
)

func TestOrderedContactSyncConvergesAcrossLocalMergeSplitAndRestart(t *testing.T) {
	a, b := newFixture(t), newFixture(t)
	aID, bID := strings.Repeat("a", 64), strings.Repeat("b", 64)
	ai := a.contactSyncDirect("telegram", "74000121", "Alice Telegram")
	aj := a.contactSyncDirect("discord", "181111111111111111", "Alice Discord")
	bi := b.contactSyncDirect("telegram", "74000121", "Alice Telegram")
	// A same-name decoy is never used to resolve an opaque key.
	decoy := b.contactSyncDirect("discord", "181111111111111112", "Alice Discord")
	authorize := func(f *fixture, self, peer string) {
		f.e.ContactSyncAuthorization(func(device, id string) bool { return self == device && peer == id })
		if err := f.s.EnableContactSync(f.ctx, self, peer); err != nil {
			t.Fatal(err)
		}
	}
	authorize(a, aID, bID)
	authorize(b, bID, aID)
	pull := func(from, to *fixture, fromID, toID string) contactsync.Snapshot {
		t.Helper()
		snapshot, err := from.e.ExportOrderedContactSync(from.ctx, fromID, toID)
		if err != nil {
			t.Fatal(err)
		}
		changed, err := to.s.ApplyContactSync(to.ctx, toID, fromID, snapshot)
		if err != nil || !changed {
			t.Fatalf("apply ordered revision: %t, %v", changed, err)
		}
		return snapshot
	}
	if _, _, err := a.e.Merge(a.ctx, nil, []int64{ai, aj}); err != nil {
		t.Fatal(err)
	}
	// The other device had an ahead clock. The observed order still lets this
	// device's later explicit split override the earlier merge.
	if _, err := a.s.DB.ExecContext(a.ctx, "UPDATE most_merge_op SET ts=?", time.Now().Add(time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	merged := pull(a, b, aID, bID)
	b.recompute()
	if b.personOf(bi) == b.personOf(decoy) {
		t.Fatal("matched a same-name replacement")
	}
	if pending, err := b.e.ContactSyncStatus(b.ctx); err != nil || pending[aID] != 1 {
		t.Fatalf("missing identity did not remain pending: %v, %v", pending, err)
	}
	bj := b.contactSyncDirect("discord", "181111111111111111", "Alice Discord")
	b.recompute()
	if b.personOf(bi) != b.personOf(bj) {
		t.Fatal("saved decision did not apply when exact identity appeared")
	}
	echo, err := b.e.ExportOrderedContactSync(b.ctx, bID, aID)
	if err != nil || len(echo.Decisions) != 0 {
		t.Fatalf("received decision echoed: %+v, %v", echo, err)
	}
	if _, _, err := b.e.Split(b.ctx, b.personOf(bi), []int64{bj}); err != nil {
		t.Fatal(err)
	}
	split := pull(b, a, bID, aID)
	if len(split.Decisions) != 1 || split.Decisions[0].Clock <= merged.Decisions[0].Clock {
		t.Fatal("observed clock did not advance for explicit split")
	}

	failed, cancel := context.WithCancel(a.ctx)
	cancel()
	if _, err := a.e.Recompute(failed); err == nil {
		t.Fatal("fixture needed a failed Graph rebuild")
	}
	if changed, err := a.s.ApplyContactSync(a.ctx, aID, bID, split); err != nil || changed {
		t.Fatalf("unchanged durable receipt was not idempotent: %t, %v", changed, err)
	}
	a.e = NewEngine(a.s)
	authorize(a, aID, bID)
	a.recompute()
	if a.personOf(ai) == a.personOf(aj) || b.personOf(bi) == b.personOf(bj) {
		t.Fatal("cross-device split did not converge through local merge and restart")
	}
	if pending, err := a.e.ContactSyncStatus(a.ctx); err != nil || pending[bID] != 0 {
		t.Fatalf("eligible overlap remained pending: %v, %v", pending, err)
	}
	if _, _, err := a.e.Merge(a.ctx, nil, []int64{ai, aj}); err != nil {
		t.Fatal(err)
	}
	remrg := pull(a, b, aID, bID)
	if remrg.Decisions[len(remrg.Decisions)-1].Clock <= split.Decisions[0].Clock {
		t.Fatal("observed split blocked later explicit merge")
	}
	b.recompute()
	if a.personOf(ai) != a.personOf(aj) || b.personOf(bi) != b.personOf(bj) {
		t.Fatal("later explicit merge did not converge")
	}
	if changed, err := b.s.ApplyContactSync(b.ctx, bID, aID, merged); err != nil || changed {
		t.Fatalf("stale ordered replay changed saved decisions: %t, %v", changed, err)
	}
	legacy, err := a.e.ExportContactSync(a.ctx, aID, bID)
	if err != nil || legacy.Version != contactsync.Version || legacy.Decisions[0].Clock != 0 {
		t.Fatalf("legacy wire changed: %+v, %v", legacy, err)
	}
	if changed, err := b.s.ApplyContactSync(b.ctx, bID, aID, legacy); changed || !errors.Is(err, contactsync.ErrOrderedRequired) {
		t.Fatalf("legacy replay replaced ordered state: %t, %v", changed, err)
	}
}

func TestOrderedContactSyncConcurrentEqualClockKeepsExplicitSplit(t *testing.T) {
	aID, bID := strings.Repeat("a", 64), strings.Repeat("b", 64)
	x := Ref{"telegram", "74000121"}
	y := Ref{"discord", "181111111111111111"}
	identity := []store.ContactSyncIdentity{{Network: x.Network, NativeID: x.NativeID}, {Network: y.Network, NativeID: y.NativeID}}
	xKey := contactsync.IdentityKey(aID, bID, x.Network, x.NativeID)
	yKey := contactsync.IdentityKey(aID, bID, y.Network, y.NativeID)
	aOps := []Op{{Kind: OpMerge, TS: 100, Args: OpArgs{Identities: []Ref{x, y}}}}
	bOps := []Op{{Kind: OpSplit, TS: 100, Args: OpArgs{Off: []Ref{x}, From: []Ref{y}}}}
	aWire := contactsync.Snapshot{Version: contactsync.OrderedVersion, Decisions: []contactsync.Decision{{Together: []string{xKey, yKey}, Clock: 100}}}
	bWire := contactsync.Snapshot{Version: contactsync.OrderedVersion, Decisions: []contactsync.Decision{{Together: []string{xKey}, ApartFrom: []string{yKey}, Clock: 100}}}
	for _, fixture := range []struct {
		ops  []Op
		peer store.ContactSyncPeer
	}{
		{aOps, store.ContactSyncPeer{ID: bID, Device: aID, Received: &bWire}},
		{bOps, store.ContactSyncPeer{ID: aID, Device: bID, Received: &aWire}},
	} {
		ordered, pending := resolveContactSync(fixture.ops, []store.ContactSyncPeer{fixture.peer}, identity)
		if len(ordered) != 2 || ordered[0].Kind != OpMerge || ordered[1].Kind != OpSplit || len(pending) != 0 {
			t.Fatalf("offline edits did not take the same order: %+v / %v", ordered, pending)
		}
	}
}
