package store

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAnalyzerOwnershipFencesPreDispatchAndTransfersUncertainReceipt(t *testing.T) {
	for _, network := range []string{"telegram", "discord"} {
		t.Run(network, func(t *testing.T) { testAnalyzerOwnershipFenceAndHandoff(t, network) })
	}
}

func testAnalyzerOwnershipFenceAndHandoff(t *testing.T, network string) {
	t.Helper()
	ctx := t.Context()
	owner, companion := openTest(t), openTest(t)
	a, b, scope := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	base := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	const login = "12345"
	shared := network + ":" + login
	const other = "discord:67890"
	put := func(s *Store, account, login, network, route, event string, id int64) AnalyzerRef {
		t.Helper()
		if err := s.UpsertAccount(ctx, &Account{ID: account, Kind: "chat", Network: network, BridgeID: network, LoginID: login}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO most_conversation(id,account_id,native_id,kind) VALUES(?,?,?,'dm')`, id, account, route); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO most_item(id,account_id,conversation_id,kind,native_id,ts) VALUES(?,?,?,'message',?,?)`,
			id, account, id, event, base.UnixMilli()); err != nil {
			t.Fatal(err)
		}
		ref := AnalyzerRef{ItemID: id, ConversationID: id, Fingerprint: AnalyzerItemFingerprint(account, event, "message", "", "{}")}
		if err := s.QueueAnalyzerRef(ctx, GlobalProfile, 0, ref, base.UnixMilli(), false); err != nil {
			t.Fatal(err)
		}
		return ref
	}
	from := put(owner, shared, login, network, "fixture-shared-route", "fixture-shared-event", 11)
	to := put(companion, shared, login, network, "fixture-shared-route", "fixture-shared-event", 44)
	independent := put(companion, other, "67890", "discord", "fixture-other-route", "fixture-other-event", 55)
	ownerBinding := AnalyzerOwnerBinding{AccountID: shared, ScopeID: scope, LocalPin: a, PeerPin: b, OwnerPin: a, Epoch: 1}
	companionBinding := AnalyzerOwnerBinding{AccountID: shared, ScopeID: scope, LocalPin: b, PeerPin: a, OwnerPin: a, Epoch: 1}
	if err := owner.StageAnalyzerOwner(ctx, ownerBinding, base.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := companion.StageAnalyzerOwner(ctx, companionBinding, base.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	notReceived := put(owner, shared, login, network, "fixture-another-route", "fixture-not-received", 14)
	if err := owner.RememberAnalyzerOwnerSource(ctx, shared, "synthetic-not-received", notReceived); err != nil {
		t.Fatal(err)
	}
	if err := owner.RememberAnalyzerOwnerSource(ctx, shared, "synthetic-shared-event", from); err != nil {
		t.Fatal(err)
	}
	if err := companion.RememberAnalyzerOwnerSource(ctx, shared, "synthetic-shared-event", to); err != nil {
		t.Fatal(err)
	}
	if err := owner.ActivateInitialAnalyzerOwner(ctx, ownerBinding, AnalyzerOwnerFence{}, base.UnixMilli()); !errors.Is(err, ErrAnalyzerOwnershipFence) {
		t.Fatalf("initial owner activated before companion fenced: %v", err)
	}
	reserve := func(s *Store, now time.Time) AnalyzerBatch {
		t.Helper()
		batch, err := s.ReserveBoundedAnalyzerArrival(ctx, GlobalProfile, now, true)
		if err != nil {
			t.Fatal(err)
		}
		return batch
	}
	if batch := reserve(owner, base.Add(time.Second)); batch.ID != 0 {
		t.Fatal("staged owner admitted model work")
	}
	localBatch := reserve(companion, base.Add(time.Second))
	if localBatch.ID == 0 || !slices.Equal(localBatch.Refs, []AnalyzerRef{independent}) {
		t.Fatal("companion shared source was admitted or unrelated account was fenced")
	}
	if err := companion.ReleaseAnalyzerBatch(ctx, localBatch); err != nil {
		t.Fatal(err)
	}
	if err := owner.ActivateInitialAnalyzerOwner(ctx, ownerBinding, AnalyzerOwnerFence{ScopeID: scope, FencedPin: b, NextOwnerPin: a, Epoch: 1}, base.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if _, err := analyzerOwnershipSource(ctx, owner.queryer(), EverythingProfile, from); !errors.Is(err, ErrAnalyzerOwnershipFence) {
		t.Fatalf("alternate profile bypassed the enrolled account's owner fence: %v", err)
	}
	put(owner, shared, login, network, "fixture-unverified-route", "fixture-unverified-event", 15)
	old := reserve(owner, base.Add(2*time.Second))
	if old.ID == 0 || !slices.Equal(old.Refs, []AnalyzerRef{from, notReceived}) {
		t.Fatal("active owner did not reserve only exact scoped sources")
	}
	if charged, err := owner.ChargeAnalyzerSourceCall(ctx, old, base.Add(2*time.Second), []AnalyzerRef{from}); err != nil || !charged {
		t.Fatalf("active owner did not claim exact first inference: %v", err)
	}
	checkpoints, err := owner.AnalyzerOwnerDispatchCheckpoints(ctx, old, []AnalyzerRef{from})
	if err != nil || len(checkpoints) != 1 || checkpoints[0].Sequence != 1 || checkpoints[0].Binding != ownerBinding {
		t.Fatalf("pre-dispatch checkpoint unavailable after committed charge: %v", err)
	}
	handoff, err := owner.FenceAnalyzerOwner(ctx, shared, a, b)
	if err != nil || handoff.Epoch != 2 || len(handoff.Receipts) != 1 || handoff.Receipts[0].State != "uncertain" ||
		len(handoff.Pending) != 1 || handoff.Pending[0].First != base.UnixMilli() || handoff.BudgetUsed != 1 || handoff.ResumeAfter <= base.UnixMilli() {
		t.Fatalf("handoff lost uncertain in-flight work: %v", err)
	}
	if err := owner.FinishAnalyzerBatch(ctx, old, base.Add(3*time.Second).UnixMilli(), []AnalyzerDecision{{Ref: from}}, true,
		func(*Store, AnalyzerDecision) (bool, error) { return true, nil }); !errors.Is(err, ErrAnalyzerOwnershipFence) {
		t.Fatalf("stale owner completed after handoff fence: %v", err)
	}
	if repeated, err := owner.FenceAnalyzerOwner(ctx, shared, a, b); err != nil || !slices.Equal(repeated.Receipts, handoff.Receipts) {
		t.Fatalf("lost acknowledgement regenerated checkpoint: %v", err)
	}
	if err := companion.InstallAnalyzerHandoff(ctx, shared, b, handoff); !errors.Is(err, ErrAnalyzerOwnershipFence) {
		t.Fatalf("unverified sender installed an owner checkpoint: %v", err)
	}
	for range 2 {
		if err := companion.InstallAnalyzerHandoff(ctx, shared, a, handoff); err != nil {
			t.Fatal(err)
		}
	}
	var waiting int
	if err := companion.DB.QueryRowContext(ctx, `SELECT count(*) FROM most_analyzer_owner_waiting WHERE scope_id=?`, scope).Scan(&waiting); err != nil || waiting != 1 {
		t.Fatalf("successor lost a pending event that is unresolved locally: %v", err)
	}
	if batch := reserve(owner, base.Add(4*time.Minute)); batch.ID != 0 {
		t.Fatal("fenced owner became eligible after a timeout")
	}
	newBatch := reserve(companion, base.Add(4*time.Minute))
	if newBatch.ID == 0 || !slices.Equal(newBatch.Refs, []AnalyzerRef{independent}) || slices.Contains(newBatch.Refs, to) {
		t.Fatal("new owner readmitted an uncertain incoming event under another local ID")
	}
	newEvent := put(companion, shared, login, network, "fixture-new-route", "fixture-new-event", 56)
	if err := companion.RememberAnalyzerOwnerSource(ctx, shared, "synthetic-new-event", newEvent); err != nil {
		t.Fatal(err)
	}
	if err := companion.ReleaseAnalyzerBatch(ctx, newBatch); err != nil {
		t.Fatal(err)
	}
	next := reserve(companion, base.Add(5*time.Minute))
	if next.ID == 0 || !slices.Contains(next.Refs, newEvent) {
		t.Fatal("new owner failed to find distinct new work")
	}
}

func TestAnalyzerOwnershipDiscordEnrollmentRequiresExactPrincipal(t *testing.T) {
	const login = "900000000000000001"
	account := Account{ID: "discord:" + login, Kind: "chat", Network: "discord", BridgeID: "discord", LoginID: login}
	if !AnalyzerSharedAccount(&account) {
		t.Fatal("verified direct Discord principal was not eligible for enrollment")
	}
	for _, tt := range []struct {
		name   string
		change func(*Account)
	}{
		{"paired history only", func(a *Account) { a.PeerDeviceID = "peer" }},
		{"wrong provider bridge", func(a *Account) { a.BridgeID, a.ID = "telegram", "telegram:"+login }},
		{"wrong local account id", func(a *Account) { a.ID = "discord:900000000000000002" }},
		{"noncanonical login", func(a *Account) { a.LoginID, a.ID = "0"+login, "discord:0"+login }},
		{"overflowed login", func(a *Account) { a.LoginID, a.ID = "18446744073709551616", "discord:18446744073709551616" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			changed := account
			tt.change(&changed)
			if AnalyzerSharedAccount(&changed) {
				t.Fatal("unverified account was eligible for shared Analyzer ownership")
			}
		})
	}
}

func TestAnalyzerOwnershipRestoreKeepsManagedAccountFenced(t *testing.T) {
	ctx := t.Context()
	s := openTest(t)
	a, b, scope := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	anchor := AnalyzerOwnerBinding{AccountID: "telegram:80001", ScopeID: scope, LocalPin: a, PeerPin: b, OwnerPin: b, Epoch: 2}
	if err := s.ResetAnalyzerOwnerVerification(ctx, []AnalyzerOwnerCheckpoint{{Binding: anchor, Sequence: 1}}); err != nil {
		t.Fatal(err)
	}
	status, err := s.AnalyzerOwnerStatus(ctx, anchor.AccountID)
	if err != nil || status.Binding != anchor || status.Phase != "fenced" || status.Verified {
		t.Fatalf("Store predating enrollment lost the host fence: %v", err)
	}
	if err := s.ReverifyAnalyzerOwner(ctx, anchor, 1); !errors.Is(err, ErrAnalyzerOwnershipFence) {
		t.Fatalf("a fenced restored scope reacquired ownership: %v", err)
	}
}

func TestAnalyzerOwnershipStartupWithoutAnchorsResetsOnlyVerifiedScopes(t *testing.T) {
	ctx := t.Context()
	s := openTest(t)
	a, b, scope := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	binding := AnalyzerOwnerBinding{AccountID: "telegram:80001", ScopeID: scope, LocalPin: a, PeerPin: b, OwnerPin: a, Epoch: 2}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO most_analyzer_owner_scope(account_id,scope_id,local_pin,peer_pin,owner_pin,epoch,phase,verified,checkpoint_seq)
		VALUES(?,?,?,?,?,?,'active',1,3)`, binding.AccountID, binding.ScopeID, binding.LocalPin, binding.PeerPin, binding.OwnerPin, binding.Epoch); err != nil {
		t.Fatal(err)
	}
	if err := s.ResetAnalyzerOwnerVerification(ctx, nil); err != nil {
		t.Fatal(err)
	}
	status, err := s.AnalyzerOwnerStatus(ctx, binding.AccountID)
	if err != nil || status.Binding != binding || status.Phase != "active" || status.Verified || status.Checkpoint != 3 {
		t.Fatalf("missing external anchor left verification live or discarded the ownership record: %+v, %v", status, err)
	}
	writer, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Rollback()
	if err := s.ResetAnalyzerOwnerVerification(ctx, nil); err != nil {
		t.Fatalf("an already unverified scope required the startup write lock: %v", err)
	}
}

func TestAnalyzerOwnershipSameEpochBackupCannotEraseAnAttempt(t *testing.T) {
	ctx := t.Context()
	owner := strings.Repeat("a", 64)
	peer := strings.Repeat("b", 64)
	a := AnalyzerOwnerBinding{AccountID: "telegram:80001", ScopeID: strings.Repeat("c", 64), LocalPin: owner, PeerPin: peer, OwnerPin: owner, Epoch: 1}
	for _, fixture := range []struct {
		name       string
		db, anchor int64
		allowed    bool
	}{{"reserved only", 0, 0, true}, {"charged before anchor and before dispatch", 1, 0, true},
		{"dispatched and restored earlier same epoch", 0, 1, false}, {"matched pre-dispatch watermark", 1, 1, true}} {
		t.Run(fixture.name, func(t *testing.T) {
			s := openTest(t)
			if _, err := s.DB.ExecContext(ctx, `INSERT INTO most_analyzer_owner_scope(account_id,scope_id,local_pin,peer_pin,owner_pin,epoch,phase,checkpoint_seq)
				VALUES(?,?,?,?,?,?,'active',?)`, a.AccountID, a.ScopeID, a.LocalPin, a.PeerPin, a.OwnerPin, a.Epoch, fixture.db); err != nil {
				t.Fatal(err)
			}
			if err := s.ResetAnalyzerOwnerVerification(ctx, []AnalyzerOwnerCheckpoint{{Binding: a, Sequence: fixture.anchor}}); err != nil {
				t.Fatal(err)
			}
			err := s.ReverifyAnalyzerOwner(ctx, a, fixture.anchor)
			if (err == nil) != fixture.allowed || err != nil && !errors.Is(err, ErrAnalyzerOwnershipFence) {
				t.Fatalf("wrong same-epoch restore admission: %v", err)
			}
		})
	}
}
