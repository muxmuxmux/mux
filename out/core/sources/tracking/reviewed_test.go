package tracking

import (
	"encoding/json"
	"testing"
	"time"

	"most/core/store"
	trk "most/core/tracking"
)

func TestTrackingRecomputeKeepsReviewedCorrectionAndNewerAutomaticFieldWins(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	if err := f.st.UpsertAccount(ctx, &store.Account{ID: AccountID, Kind: "native", Network: Network}); err != nil {
		t.Fatal(err)
	}
	chat, _, err := f.st.EnsureConversation(ctx, "tracking/reviewed-fixture", AccountID, "thread")
	if err != nil {
		t.Fatal(err)
	}
	old := trk.Details{Kind: trk.KindFlight, Status: trk.FlightScheduled, Date: "2026-12-12", Airline: "AC", Number: "856"}
	old.From.Gate = "C48"
	card, _ := json.Marshal(old)
	res, err := f.st.DB.ExecContext(ctx, `INSERT INTO most_tracking(conversation_id,kind,status,card,created_ts,updated_ts) VALUES(?,?,?,?,1,1)`,
		chat, old.Kind, old.Status, string(card))
	if err != nil {
		t.Fatal(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	insert := func(native string, ts int64, finding trk.Finding) {
		t.Helper()
		raw, err := json.Marshal(finding)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.st.DB.ExecContext(ctx, `INSERT INTO most_tracking_source(tracking_id,item_native_id,ts,authenticated,method,finding)
			VALUES(?,?,?,1,?,?)`, id, native, ts, finding.Method, string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	priorTS, approvalTS := f.now.Add(-2*time.Hour).UnixMilli(), f.now.Add(-time.Hour).UnixMilli()
	insert("fixture-automatic", priorTS, trk.Finding{Method: trk.MethodRules, Details: old})
	base, ok := trk.ReviewFieldVersion(old, "fixture-automatic", priorTS)
	if !ok {
		t.Fatal("missing prior source")
	}
	review, ok := (trk.MissingFact{Field: "departure_gate", Value: "D33"}).Finding(trk.KindFlight, toronto)
	if !ok {
		t.Fatal("invalid fixture")
	}
	review.ReviewAfter = &base
	approvedCard := old
	if !trk.ApplyReviewedCorrection(&approvedCard, review, base, approvalTS) {
		t.Fatal("could not prepare approved state")
	}
	// Commit a correction after the first fold has read its source rows. Keep the
	// same updated_ts to exercise the card comparison even within one clock tick.
	committed := false
	f.e.o.Now = func() time.Time {
		if !committed {
			committed = true
			insert("fixture-approved", approvalTS, review)
			raw, _ := json.Marshal(approvedCard)
			if _, err := f.st.DB.ExecContext(ctx, `UPDATE most_tracking SET card=? WHERE id=?`, string(raw), id); err != nil {
				t.Fatal(err)
			}
		}
		return f.now
	}
	_, after, err := f.e.recompute(ctx, id)
	if err != nil || !committed || after.From.Gate != "D33" || !after.GateChanged {
		t.Fatalf("recompute lost a concurrently approved correction: %+v %v", after.From, err)
	}

	later := old
	later.From.Gate = "A19"
	for _, ts := range []int64{approvalTS, f.now.UnixMilli()} {
		insert("fixture-authoritative-"+time.UnixMilli(ts).Format(time.RFC3339), ts, trk.Finding{Method: trk.MethodRules, Details: later})
		_, after, err = f.e.recompute(ctx, id)
		if err != nil || after.From.Gate != "A19" {
			t.Fatalf("same-time or newer automatic source did not win: %+v %v", after.From, err)
		}
	}
}
