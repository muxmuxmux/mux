package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestIncomingBatchCoalescesAndKeepsOneDurableReservation(t *testing.T) {
	ctx := t.Context()
	s := openTest(t)
	base := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	insert := func(id int64, after time.Duration) {
		t.Helper()
		if err := s.QueueAnalyzerRef(ctx, GlobalProfile, 0, AnalyzerRef{ItemID: id, ConversationID: 7, Fingerprint: "fixture"},
			base.Add(after).UnixMilli(), false); err != nil {
			t.Fatal(err)
		}
	}
	window := func(want time.Duration) {
		t.Helper()
		got, err := s.IncomingNextWindow(ctx, GlobalProfile, false)
		if err != nil || got != base.Add(want).UnixMilli() {
			t.Fatalf("incoming window = %d, want %d: %v", got, base.Add(want).UnixMilli(), err)
		}
	}
	insert(1, 0)
	window(750 * time.Millisecond)
	insert(2, 500*time.Millisecond)
	window(1250 * time.Millisecond)
	insert(3, 1100*time.Millisecond)
	insert(4, 1750*time.Millisecond)
	window(2 * time.Second)
	if batch, err := s.ReserveIncomingBatch(ctx, GlobalProfile, base.Add(1900*time.Millisecond), false); batch.ID != 0 || err != nil {
		t.Fatalf("started before bounded burst window: %+v, %v", batch, err)
	}
	first, err := s.ReserveIncomingBatch(ctx, GlobalProfile, base.Add(2*time.Second), false)
	if err != nil || first.ID == 0 || len(first.Refs) != 4 {
		t.Fatalf("burst wasn't coalesced as a single batch: %+v, %v", first, err)
	}
	booked := func(context.Context, *sql.Tx) error { return nil }
	if charged, err := s.ChargeIncomingSourceCall(ctx, first, base.Add(2*time.Second), first.Refs, booked); !charged || err != nil {
		t.Fatalf("first reservation not charged: %t, %v", charged, err)
	}
	insert(5, 2300*time.Millisecond)
	insert(6, 2800*time.Millisecond)
	if batch, err := s.ReserveIncomingBatch(ctx, GlobalProfile, base.Add(10*time.Second), false); batch.ID != 0 || err != nil {
		t.Fatalf("concurrent arrival opened a second lease: %+v, %v", batch, err)
	}
	if err := s.ReleaseAnalyzerBatch(ctx, first); err != nil {
		t.Fatal(err)
	}
	window(4 * time.Second)
	second, err := s.ReserveIncomingBatch(ctx, GlobalProfile, base.Add(4*time.Second), false)
	if err != nil || second.ID <= first.ID || len(second.Refs) != 2 || second.Refs[0].ItemID != 5 || second.Refs[1].ItemID != 6 {
		t.Fatalf("arrivals while active weren't folded into the next run: %+v, %v", second, err)
	}
	refused := errors.New("fixture budget rejection")
	if charged, err := s.ChargeIncomingSourceCall(ctx, second, base.Add(4*time.Second), second.Refs, func(context.Context, *sql.Tx) error { return refused }); charged || !errors.Is(err, refused) {
		t.Fatalf("a refused budget charged its inputs: %t, %v", charged, err)
	}
	if charged, err := s.ChargeIncomingSourceCall(ctx, second, base.Add(4*time.Second), second.Refs, booked); !charged || err != nil {
		t.Fatalf("budget rollback lost the waiting sources: %t, %v", charged, err)
	}
	if charged, err := s.ChargeIncomingSourceCall(ctx, second, base.Add(4*time.Second), second.Refs, booked); charged || err != nil {
		t.Fatalf("the same reservation charged twice: %t, %v", charged, err)
	}
}

func TestAnalyzerMigrationFromV66PreservesExistingEvidence(t *testing.T) {
	ctx := t.Context()
	db, err := SchemaTemplate(ctx, 66)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := New(db)
	profile := GlobalProfile
	const oldTS = 1762678800000
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO most_analyzer_scope(profile_id,generation,chats) VALUES (?,7,'[]')`, profile); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO most_analyzer_ref(profile_id,item_id,conversation_id,fingerprint,first_ts,last_ts,pending,proposal)
		VALUES (?,1,1,'old',?,?,0,'fixture proposal'),(?,2,1,'pending',?,?,1,'')`,
		profile, oldTS, oldTS, profile, oldTS+1000, oldTS+1000); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.Upgrade(ctx); err != nil {
			t.Fatal(err)
		}
		scope, err := s.AnalyzerScope(ctx, profile)
		if err != nil || !scope.Enabled || scope.Generation != 7 {
			t.Fatalf("migrated scope: %+v, %v", scope, err)
		}
		fresh, err := s.AnalyzerScope(ctx, EverythingProfile)
		if err != nil || !fresh.Enabled || fresh.Generation != 0 {
			t.Fatalf("fresh scope: %+v, %v", fresh, err)
		}
		reviews, err := s.AnalyzerReviews(ctx, profile)
		if err != nil || len(reviews) != 1 || reviews[0].Proposal != "fixture proposal" {
			t.Fatalf("preserved reviews: %+v, %v", reviews, err)
		}
		q, err := s.AnalyzerQueue(ctx, profile)
		if err != nil || q.NextWindowTS != oldTS+31000 || len(q.Refs) != 1 || q.Refs[0].ItemID != 2 {
			t.Fatalf("preserved pending evidence: %+v, %v", q, err)
		}
	}
	var version int
	var integrity string
	if err := s.DB.QueryRowContext(ctx, "SELECT version FROM most_version").Scan(&version); err != nil || version != CurrentSchemaVersion() {
		t.Fatalf("schema %d %v", version, err)
	}
	if err := s.DB.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity %s %v", integrity, err)
	}
}

func TestBoundedAnalyzerArrivalRotatesDurablyWithoutSettlingFailures(t *testing.T) {
	ctx, profile := t.Context(), GlobalProfile
	path := filepath.Join(t.TempDir(), "bounded.db")
	open := func() *Store {
		t.Helper()
		db, err := sql.Open("sqlite3", "file:"+path+"?_foreign_keys=on&_txlock=immediate")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		s := New(db)
		if err := s.Upgrade(ctx); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	base := time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)
	for _, id := range []int64{1, 2, 3} {
		if err := s.QueueAnalyzerRef(ctx, profile, 0, AnalyzerRef{ItemID: id, ConversationID: 7, Fingerprint: "fixture"}, base.UnixMilli(), false); err != nil {
			t.Fatal(err)
		}
	}
	reserve := func(at time.Time, want int64) AnalyzerBatch {
		t.Helper()
		b, err := s.ReserveBoundedAnalyzerArrival(ctx, profile, at, false)
		if err != nil || b.ID == 0 || len(b.Refs) != 3 || b.Refs[0].ItemID != want {
			t.Fatalf("bounded reservation first ref %d: %+v, %v", want, b, err)
		}
		return b
	}
	advance := func(b AnalyzerBatch, at time.Time) {
		t.Helper()
		if charged, err := s.ChargeAnalyzerSourceCall(ctx, b, at, b.Refs[:1]); err != nil || !charged {
			t.Fatalf("charge one source: %t, %v", charged, err)
		}
		if charged, err := s.ChargeAnalyzerSourceCall(ctx, b, at, b.Refs[:1]); err != nil || charged {
			t.Fatalf("duplicate charge: %t, %v", charged, err)
		}
		if err := s.ReleaseAnalyzerBatch(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	at := base.Add(5 * time.Second)
	first := reserve(at, 1)
	if charged, err := s.ChargeAnalyzerSourceCall(ctx, first, at, first.Refs[:2]); err != nil || charged {
		t.Fatalf("charged more than the permitted source: %t, %v", charged, err)
	}
	advance(first, at)
	if err := s.DB.Close(); err != nil {
		t.Fatal(err)
	}
	s = open()
	if b, err := s.ReserveBoundedAnalyzerArrival(ctx, profile, at.Add(time.Minute), false); err != nil || b.ID != 0 {
		t.Fatalf("durable pacing bypassed: %+v, %v", b, err)
	}
	at = at.Add(2 * time.Minute)
	advance(reserve(at, 2), at)
	at = at.Add(4 * time.Minute)
	advance(reserve(at, 3), at)
	at = at.Add(8 * time.Minute)
	wrapped := reserve(at, 1)
	// An edit can supersede the rented source before charging. Its new revision stays queued.
	ref := wrapped.Refs[0]
	ref.Fingerprint = "edited fixture"
	if err := s.QueueAnalyzerRef(ctx, profile, 0, ref, at.UnixMilli(), true); err != nil {
		t.Fatal(err)
	}
	if charged, err := s.ChargeAnalyzerSourceCall(ctx, wrapped, at, wrapped.Refs[:1]); err != nil || charged {
		t.Fatalf("stale source charged: %t, %v", charged, err)
	}
	if calls, err := s.AnalyzerCalls(ctx, profile, base.Format(time.DateOnly)); err != nil || calls != 3 {
		t.Fatalf("failed admissions changed the daily ledger: %d, %v", calls, err)
	}
	if q, err := s.AnalyzerQueue(ctx, profile); err != nil || len(q.Refs) != 3 || q.Refs[0] != ref {
		t.Fatalf("failed attempts consumed pending revisions: %+v, %v", q, err)
	}
}

func TestIncomingBatchConsumesExactChargedRevisionsOnUncertainTurn(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "incoming.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := New(db)
	if err := s.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)
	refs := []AnalyzerRef{{ItemID: 1, ConversationID: 1, Fingerprint: "first"},
		{ItemID: 2, ConversationID: 2, Fingerprint: "second"}, {ItemID: 3, ConversationID: 2, Fingerprint: "overflow"}}
	for _, ref := range refs {
		if err := s.QueueAnalyzerRef(ctx, GlobalProfile, 0, ref, base.UnixMilli(), false); err != nil {
			t.Fatal(err)
		}
	}
	now := base.Add(5 * time.Second)
	batch, err := s.ReserveIncomingBatch(ctx, GlobalProfile, now, false)
	if err != nil || batch.ID == 0 || len(batch.Refs) != len(refs) {
		t.Fatalf("incoming batch not reserved: %+v, %v", batch, err)
	}
	if charged, err := s.ChargeIncomingSourceCall(ctx, batch, now, batch.Refs[:2], func(context.Context, *sql.Tx) error { return nil }); err != nil || !charged {
		t.Fatalf("incoming batch not charged: %t, %v", charged, err)
	}
	// No completed reply follows this dispatch. Releasing the lease must not retry inputs
	// whose Matter tools might already have committed, and must leave omitted inputs queued.
	if err := s.ReleaseAnalyzerBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	if err := s.QueueAnalyzerRef(ctx, GlobalProfile, 0, refs[0], now.UnixMilli(), false); err != nil {
		t.Fatal(err)
	}
	queue, err := s.AnalyzerQueue(ctx, GlobalProfile)
	if err != nil || len(queue.Refs) != 1 || queue.Refs[0] != refs[2] {
		t.Fatalf("unsettled outcome retried or overflow dropped: %+v, %v", queue, err)
	}
	edited := refs[0]
	edited.Fingerprint = "updated first"
	if err := s.QueueAnalyzerRef(ctx, GlobalProfile, 0, edited, now.UnixMilli(), true); err != nil {
		t.Fatal(err)
	}
	queue, err = s.AnalyzerQueue(ctx, GlobalProfile)
	if err != nil || len(queue.Refs) != 2 {
		t.Fatalf("a genuinely changed revision was lost: %+v, %v", queue, err)
	}
}

func TestAnalyzerAdaptiveBatchTimingAndBudgetAcrossRestart(t *testing.T) {
	ctx := t.Context()
	profile := GlobalProfile
	path := filepath.Join(t.TempDir(), "analyzer.db")
	open := func() *Store {
		t.Helper()
		db, err := sql.Open("sqlite3", "file:"+path+"?_foreign_keys=on&_txlock=immediate")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		s := New(db)
		if err := s.Upgrade(ctx); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	base := time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)
	put := func(id int64, at time.Time) {
		t.Helper()
		err := s.QueueAnalyzerRef(ctx, profile, 0, AnalyzerRef{ItemID: id, ConversationID: 1, Fingerprint: "fixture"}, at.UnixMilli(), false)
		if err != nil {
			t.Fatal(err)
		}
	}
	check := func(at time.Time, want bool) AnalyzerBatch {
		t.Helper()
		b, err := s.ReserveAnalyzerBatch(ctx, profile, at)
		if err != nil || (b.ID != 0) != want {
			t.Fatalf("reserve at %v: %+v %v", at, b, err)
		}
		return b
	}
	window := func(want time.Time) {
		t.Helper()
		got, err := s.AnalyzerNextWindow(ctx, profile)
		if err != nil || got != want.UnixMilli() {
			t.Fatalf("window = %v, %v, want %v", time.UnixMilli(got), err, want)
		}
	}
	charge := func(b AnalyzerBatch, at time.Time) {
		t.Helper()
		if accepted, err := s.ChargeAnalyzerCall(ctx, b, at); err != nil || !accepted {
			t.Fatalf("charge: %v %v", accepted, err)
		}
		if accepted, err := s.ChargeAnalyzerCall(ctx, b, at); err != nil || accepted {
			t.Fatalf("replayed charge: %v %v", accepted, err)
		}
		if err := s.ReleaseAnalyzerBatch(ctx, b); err != nil {
			t.Fatal(err)
		}
	}

	put(1, base)
	for id := int64(2); id <= 21; id++ {
		put(id, base.Add(4*time.Second))
	}
	put(1, base.Add(4500*time.Millisecond))
	at := base.Add(5 * time.Second)
	window(at)
	check(at.Add(-time.Millisecond), false)
	b := check(at, true)
	if len(b.Refs) != AnalyzerBatchLimit || b.Refs[0].ItemID != 1 || b.Refs[19].ItemID != 20 {
		t.Fatalf("batch must select oldest 20: %+v", b.Refs)
	}
	charge(b, at)
	if err := s.DB.Close(); err != nil {
		t.Fatal(err)
	}
	s = open()

	for i, minutes := range []int{2, 4, 8, 16, 32, 60, 60} {
		next := at.Add(time.Duration(minutes) * time.Minute)
		put(int64(22+i), at.Add(time.Second))
		window(next)
		if i == 0 {
			triggerTime := at.Add(30 * time.Second)
			trigger, err := s.ReserveAnalyzerTriggerBatch(ctx, profile, triggerTime)
			if err != nil || trigger.ID == 0 {
				t.Fatalf("targeted run incorrectly inherited ordinary wait: %+v %v", trigger, err)
			}
			charge(trigger, triggerTime)
			window(next)
		}
		check(next.Add(-time.Millisecond), false)
		if i == 6 {
			check(next, false) // Eight model calls used, including the explicit trigger.
			break
		}
		charge(check(next, true), next)
		at = next
	}
	if count, err := s.AnalyzerCalls(ctx, profile, base.Format(time.DateOnly)); err != nil || count != 8 {
		t.Fatalf("daily calls = %d, %v", count, err)
	}

	// A new day's first arrival after quiet resets the ordinary delay and opens a fixed fast window,
	// with the earlier pending sources still present.
	next := base.AddDate(0, 0, 1)
	put(29, next)
	window(next.Add(5 * time.Second))
	check(next.Add(5*time.Second-time.Millisecond), false)
	fast := check(next.Add(5*time.Second), true)
	if len(fast.Refs) < 2 || fast.Refs[0].ItemID != 29 || fast.Refs[1].ItemID != 1 {
		t.Fatalf("the new arrival must run promptly without dropping the old backlog: %+v", fast.Refs)
	}
	charge(fast, next.Add(5*time.Second))
	window(next.Add(2*time.Minute + 5*time.Second))
}

func TestAnalyzerOrdinaryWindowAndPauseEpoch(t *testing.T) {
	ctx := t.Context()
	profile := GlobalProfile
	s := openTest(t)
	base := time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)
	put := func(id int64, generation int64, at time.Time) error {
		t.Helper()
		return s.QueueAnalyzerRef(ctx, profile, generation, AnalyzerRef{ItemID: id, ConversationID: 1, Fingerprint: "fixture"}, at.UnixMilli(), false)
	}
	if err := put(1, 0, base); err != nil {
		t.Fatal(err)
	}
	at := base.Add(5 * time.Second)
	first, err := s.ReserveAnalyzerBatch(ctx, profile, at)
	if err != nil || first.ID == 0 {
		t.Fatalf("initial fast window: %+v %v", first, err)
	}
	if err := s.FinishAnalyzerBatch(ctx, first, at.UnixMilli(), []AnalyzerDecision{{Ref: first.Refs[0], Proposal: "staged review"}}, false,
		func(*Store, AnalyzerDecision) (bool, error) { return true, nil }); err != nil {
		t.Fatal(err)
	}
	if err := s.ReleaseAnalyzerBatch(ctx, first); err != nil {
		t.Fatal(err)
	}

	ordinary := base.Add(40 * time.Second)
	for i := range 5 {
		if err := put(int64(i+2), 0, ordinary.Add(time.Duration(i*29)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	ready := ordinary.Add(2 * time.Minute)
	if got, err := s.AnalyzerNextWindow(ctx, profile); err != nil || got != ready.UnixMilli() {
		t.Fatalf("continuous arrivals: %v %v", time.UnixMilli(got), err)
	}
	b, err := s.ReserveAnalyzerBatch(ctx, profile, ready)
	if err != nil || len(b.Refs) != 5 {
		t.Fatalf("ready ordinary batch: %+v %v", b, err)
	}
	if err := s.SetAnalyzerEnabled(ctx, profile, 0, false); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ChargeAnalyzerCall(ctx, b, ready); err != nil || ok {
		t.Fatalf("paused reservation accepted: %v %v", ok, err)
	}
	if err := s.ReleaseAnalyzerBatch(ctx, b); err != nil {
		t.Fatal(err)
	}
	if got, err := s.AnalyzerNextWindow(ctx, profile); err != nil || got != 0 {
		t.Fatalf("paused window: %v %v", got, err)
	}
	var pending int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM most_analyzer_ref WHERE pending=1`).Scan(&pending); err != nil || pending != 0 {
		t.Fatalf("pause retained unprocessed evidence: %d %v", pending, err)
	}
	if reviews, err := s.AnalyzerReviews(ctx, profile); err != nil || len(reviews) != 1 || reviews[0].Proposal != "staged review" {
		t.Fatalf("pause lost staged review: %+v %v", reviews, err)
	}
	if err := put(7, 0, ready); !errors.Is(err, ErrAnalyzerScopeChanged) {
		t.Fatalf("stale scope: %v", err)
	}
	if err := put(7, 1, ready); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPref(ctx, "", "profile.active", EverythingProfile); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAnalyzerEnabled(ctx, profile, 1, true); !errors.Is(err, ErrInboxFollowupProfile) {
		t.Fatalf("inactive profile bypassed setting guard: %v", err)
	}
	if err := put(8, 1, ready); !errors.Is(err, ErrInboxFollowupProfile) {
		t.Fatalf("inactive profile bypassed intake guard: %v", err)
	}
	if err := s.SetPref(ctx, "", "profile.active", profile); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAnalyzerEnabled(ctx, profile, 1, true); err != nil {
		t.Fatal(err)
	}
	resume := ready.Add(time.Minute)
	if err := put(9, 2, resume); err != nil {
		t.Fatal(err)
	}
	q, err := s.AnalyzerQueue(ctx, profile)
	if err != nil || len(q.Refs) != 1 || q.Refs[0].ItemID != 9 || q.NextWindowTS != resume.Add(5*time.Second).UnixMilli() {
		t.Fatalf("resumed queue: %+v %v", q, err)
	}
}

func TestAnalyzerManualReservationSkipsArrivalTimingAndPreservesLease(t *testing.T) {
	s, ctx := rosterStore(t)
	now := time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)
	if err := s.QueueAnalyzerRef(ctx, GlobalProfile, 0, AnalyzerRef{
		ItemID: 1, ConversationID: 1, Fingerprint: "fixture",
	}, now.UnixMilli(), false); err != nil {
		t.Fatal(err)
	}
	if batch, err := s.ReserveAnalyzerBatch(ctx, GlobalProfile, now); err != nil || batch.ID != 0 {
		t.Fatalf("automatic bypassed debounce: %+v, %v", batch, err)
	}
	batch, err := s.ReserveManualAnalyzerBatch(ctx, GlobalProfile, now)
	if err != nil || batch.ID == 0 || len(batch.Refs) != 1 {
		t.Fatalf("manual did not reserve pending evidence: %+v, %v", batch, err)
	}
	if overlap, err := s.ReserveManualAnalyzerBatch(ctx, GlobalProfile, now); err != nil || overlap.ID != 0 {
		t.Fatalf("manual took concurrent reservation: %+v, %v", overlap, err)
	}
	if charged, err := s.ChargeAnalyzerCall(ctx, batch, now); err != nil || !charged {
		t.Fatalf("manual bypassed daily charge: %v, %v", charged, err)
	}
	if err := s.ReleaseAnalyzerBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	if overlap, err := s.ReserveManualAnalyzerBatch(ctx, GlobalProfile, now.Add(29*time.Second)); err != nil || overlap.ID != 0 {
		t.Fatalf("manual bypassed last-run spacing: %+v, %v", overlap, err)
	}
}
