package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"most/core/sources/gmail"
	"most/core/store"
	trk "most/core/tracking"
)

// analyzerTrackingKeptPoll is the poll time the fixtures plan: 2100-01-01 UTC, ahead of the fixture
// clock and the real one. Their trackings have no live-update service, so the tests do not depend
// on what a timer pass does with a due poll; they assert that a review leaves the plan as it was.
const analyzerTrackingKeptPoll = 4_102_444_800_000

func TestAnalyzerTrackingReviewAcceptsOnlyOneVerifiedMissingFact(t *testing.T) {
	clock := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	c, _ := newBareCoreWith(t, func() time.Time { return clock }, time.UTC)
	ctx := c.ctx
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := c.Store.DB.ExecContext(ctx, query, args...)
		check(err)
	}
	const trackingAccount = "tracking:device"
	check(c.Store.UpsertAccount(ctx, &store.Account{ID: trackingAccount, Kind: "native", Network: "tracking"}))
	check(c.Store.UpsertAccount(ctx, &store.Account{ID: "fixture-mail", Kind: "native", Network: "gmail"}))
	check(c.Store.UpsertAccount(ctx, &store.Account{ID: "fixture-private", Kind: "native", Network: "gmail"}))
	profile, err := c.Store.CreateProfile(ctx, "Fixture private", "", "")
	check(err)
	check(c.Store.SetAccountMember(ctx, profile.ID, "fixture-private", true))
	type fixture struct{ item, tracking, conversation int64 }
	create := func(label, account string, details trk.Details, text, quoted, dmarc string) fixture {
		t.Helper()
		chat, _, err := c.Store.EnsureConversation(ctx, "email/"+label, account, "email_thread")
		check(err)
		payload, err := json.Marshal(gmail.Payload{Subject: label, Text: text, Quoted: quoted,
			From: gmail.Address{Addr: "carrier@example.com"}, Auth: &gmail.AuthResult{DMARC: dmarc, Domain: "example.com", Server: "mx.google.com"}})
		check(err)
		item := &store.Item{AccountID: account, ConversationID: chat, NativeID: "review-mail/" + label,
			Kind: "email", TS: clock.UnixMilli(), Summary: "A fictional tracking notice", Payload: payload}
		_, err = c.Store.InsertItem(ctx, item, false)
		check(err)
		tracking, _, err := c.Store.EnsureConversation(ctx, "tracking/"+label, trackingAccount, "thread")
		check(err)
		check(c.Store.SetConversationTitle(ctx, tracking, label))
		card, err := json.Marshal(details)
		check(err)
		res, err := c.Store.DB.ExecContext(ctx, `INSERT INTO most_tracking(conversation_id,kind,status,card,next_poll_ts,created_ts,updated_ts)
			VALUES(?,?,?,?,?,1,1)`, tracking, details.Kind, details.Status, string(card), analyzerTrackingKeptPoll)
		check(err)
		id, err := res.LastInsertId()
		check(err)
		finding := trk.Finding{Method: trk.MethodRules, Details: details}
		jsonFinding, err := json.Marshal(finding)
		check(err)
		exec(`INSERT INTO most_tracking_source(tracking_id,item_native_id,ts,authenticated,method,finding) VALUES(?,?,?,1,?,?)`,
			id, item.NativeID, item.TS, trk.MethodRules, string(jsonFinding))
		for _, key := range finding.Keys() {
			exec(`INSERT INTO most_tracking_key(tracking_id,type,value) VALUES(?,?,?)`, id, key.Type, key.Value)
		}
		origin, err := json.Marshal(store.TrackingOrigin{Source: "email", ItemID: item.ID, ConversationID: chat, NativeID: item.NativeID})
		check(err)
		_, err = c.Store.InsertItem(ctx, &store.Item{AccountID: trackingAccount, ConversationID: tracking,
			NativeID: "trk/" + label, Kind: "tracking", EventType: "most.tracking", TS: item.TS, Payload: origin}, false)
		check(err)
		cv, err := c.Store.GetConversation(ctx, chat)
		check(err)
		check(c.enqueueAnalyzerItem(ctx, item, cv, false))
		return fixture{item.ID, id, tracking}
	}
	flight := trk.Details{Kind: trk.KindFlight, Status: trk.FlightScheduled, Airline: "AC", Number: "856", Date: "2026-12-12"}
	positive := create("Example Flight", "fixture-mail", flight, "Boarding position: B12", "", "pass")
	quoted := create("Quoted Flight", "fixture-mail", flight, "On Friday, Someone wrote:\nBoarding position: Z12", "Boarding position: Z13", "pass")
	known := flight
	known.From.Gate = "C48"
	alreadyDetected := create("Known Gate", "fixture-mail", known, "Departure gate: C48", "", "pass")
	wrongAccount := create("Private Flight", "fixture-private", flight, "Boarding position: Z12", "", "pass")
	spoof := create("Spoof Flight", "fixture-mail", flight, "Boarding position: Z15", "", "fail")
	parcel := trk.Details{Kind: trk.KindDelivery, Status: trk.StageInTransit, Parcels: []trk.Parcel{{Carrier: "ups", Number: "1Z999AA10123456784"}}}
	stale := create("Example Parcel", "fixture-mail", parcel, "Expected at your address: 2026-12-14", "", "pass")
	check(c.runAnalyzerBatch(ctx, store.GlobalProfile, analyzerFake(func(_ context.Context, input []analyzerCandidate) ([]analyzerProposal, error) {
		var out []analyzerProposal
		for _, p := range input {
			expect := p.Ref == positive.item || p.Ref == stale.item
			if (p.Tracking != nil) != expect || p.Ref == wrongAccount.item {
				t.Fatalf("unexpected Tracking allowance for fixture item %d", p.Ref)
			}
			decision := "noop"
			if expect {
				decision = "tracking_update"
			}
			out = append(out, analyzerProposal{Ref: p.Ref, Decision: decision})
		}
		return out, nil
	}), true))
	get := func() []analyzerReviewView {
		t.Helper()
		out, err := c.readAnalyzerReviews(ctx, store.GlobalProfile)
		check(err)
		return out
	}
	var gate, day analyzerReviewView
	for _, r := range get() {
		switch r.ItemID {
		case positive.item:
			gate = r
		case stale.item:
			day = r
		case quoted.item, alreadyDetected.item, wrongAccount.item, spoof.item:
			t.Fatal("unverified or duplicate evidence surfaced a Tracking review")
		}
	}
	if gate.Progress != "Departure gate: B12" || gate.TrackingLink == nil || day.Progress != "Expected delivery: 2026-12-14" {
		t.Fatalf("missing exact tracking review facts: gate=%+v day=%+v", gate, day)
	}
	accept := func(r analyzerReviewView) error {
		t.Helper()
		result, err := callInboxFollowupFixture(t, c, "analyzer.resolve", map[string]any{"profile_id": store.GlobalProfile,
			"item_id": r.ItemID, "review_revision": r.ReviewRevision, "text": "accept"})
		if err == nil && result.(analyzerResolution).Followup != nil {
			t.Fatal("accepting a Tracking update created a Follow-up")
		}
		return err
	}
	exec(`UPDATE most_tracking SET card=json_set(card,'$.expected_ts',123,'$.expected_date','2026-12-15') WHERE id=?`, stale.tracking)
	if err := accept(day); !errors.Is(err, store.ErrAnalyzerReviewChanged) {
		t.Fatalf("review overwrote an automatic fact: %v", err)
	}
	check(accept(gate))
	if err := accept(gate); !errors.Is(err, store.ErrAnalyzerReviewChanged) {
		t.Fatalf("accepted Tracking review replayed: %v", err)
	}
	var got string
	var polled, sources int
	check(c.Store.DB.QueryRowContext(ctx, `SELECT json_extract(card,'$.from.gate'),next_poll_ts FROM most_tracking WHERE id=?`, positive.tracking).Scan(&got, &polled))
	check(c.Store.DB.QueryRowContext(ctx, `SELECT count(*) FROM most_tracking_source WHERE tracking_id=? AND method=?`, positive.tracking, trk.MethodReviewed).Scan(&sources))
	if got != "B12" || polled != analyzerTrackingKeptPoll || sources != 1 {
		t.Fatal("review did not record exactly one local fact or changed polling")
	}
	old := trk.Finding{Method: trk.MethodReviewed, Details: trk.Details{Kind: trk.KindFlight, From: trk.Place{Gate: "B12"}}}
	newer := trk.Finding{Method: trk.MethodRules, Details: known}
	if folded := trk.Fold([]trk.Evidence{{TS: 1, Finding: newer}, {TS: 2, Finding: old}}); folded.From.Gate != "C48" {
		t.Fatal("a confirmed gate did not take precedence over reviewed evidence")
	}
	encoded, err := analyzerRuntimePrompt([]analyzerCandidate{{Ref: 1, Tracking: &analyzerTrackingObservation{Kind: "flight"}}})
	check(err)
	if !strings.Contains(encoded, "tracking_update") {
		t.Fatal("eligible row did not select the Tracking template")
	}
	typed := []analyzerCandidate{{Ref: 1, Tracking: &analyzerTrackingObservation{Kind: "flight"}}}
	const nativeReply = `[{"ref":1,"decision":"tracking_update"}]`
	_, err = decodeAnalyzerRuntimeOutput(typed, nativeReply)
	check(err)
	if _, err = decodeAnalyzerRuntimeOutput([]analyzerCandidate{{Ref: 1}}, nativeReply); !errors.Is(err, errAnalyzerIneligibleDecision) {
		t.Fatal("a Tracking model decision was permitted on a legacy unbound row")
	}
	if _, err = decodeAnalyzerRuntimeOutput(typed, `[{"ref":1,"decision":"tracking_update","progress":"fabricated update"}]`); !errors.Is(err, errAnalyzerInvalidOutput) {
		t.Fatal("model-supplied Tracking data bypassed the source verifier")
	}
}

func TestAnalyzerTrackingCorrectsOnlyNewerSameSenderFacts(t *testing.T) {
	clock := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	c, _ := newBareCoreWith(t, func() time.Time { return clock }, time.UTC)
	ctx := c.ctx
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := c.Store.DB.ExecContext(ctx, sql, args...)
		check(err)
	}
	const nativeTracking = "tracking:device"
	const mail = "fixture-mail"
	const otherMail = "fixture-other-mail"
	for _, id := range []string{mail, otherMail} {
		check(c.Store.UpsertAccount(ctx, &store.Account{ID: id, Kind: "native", Network: "gmail"}))
	}
	check(c.Store.UpsertAccount(ctx, &store.Account{ID: nativeTracking, Kind: "native", Network: "tracking"}))
	setAnalyzerEnabledForTest(t, ctx, c.Store, store.GlobalProfile, true)
	type tracked struct{ id, chat int64 }
	newTracked := func(label string, card trk.Details) tracked {
		t.Helper()
		chat, _, err := c.Store.EnsureConversation(ctx, "tracking/"+label, nativeTracking, "thread")
		check(err)
		check(c.Store.SetConversationTitle(ctx, chat, label))
		raw, err := json.Marshal(card)
		check(err)
		res, err := c.Store.DB.ExecContext(ctx, `INSERT INTO most_tracking(conversation_id,kind,status,card,next_poll_ts,created_ts,updated_ts)
			VALUES(?,?,?,?,?,1,1)`, chat, card.Kind, card.Status, string(raw), analyzerTrackingKeptPoll)
		check(err)
		id, err := res.LastInsertId()
		check(err)
		for _, key := range trk.KeysOf(&card) {
			exec(`INSERT INTO most_tracking_key(tracking_id,type,value) VALUES(?,?,?)`, id, key.Type, key.Value)
		}
		return tracked{id, chat}
	}
	var nextUID uint32 = 100
	const originalMailbox = "[Gmail]/All Mail"
	const mailboxGeneration = 8
	addSource := func(row tracked, details trk.Details, label, account, from, dmarc, text string, ts time.Time) *store.Item {
		t.Helper()
		chat, _, err := c.Store.EnsureConversation(ctx, "email/"+label, account, "email_thread")
		check(err)
		nextUID++
		payload, err := json.Marshal(gmail.Payload{Subject: label, Text: text, GmMsgID: "fixture-gmail-" + label,
			UID: nextUID, UIDValidity: mailboxGeneration,
			AttachmentSource: &gmail.AttachmentSource{Mailbox: originalMailbox, UID: nextUID, UIDValidity: mailboxGeneration},
			From:             gmail.Address{Addr: from}, Auth: &gmail.AuthResult{DMARC: dmarc, Domain: "example.com", Server: "mx.google.com"}})
		check(err)
		it := &store.Item{AccountID: account, ConversationID: chat, NativeID: "correction-mail/" + label,
			Kind: "email", TS: ts.UnixMilli(), Summary: "Fictional Tracking correction", Payload: payload}
		_, err = c.Store.InsertItem(ctx, it, false)
		check(err)
		raw, err := json.Marshal(trk.Finding{Method: trk.MethodRules, Details: details})
		check(err)
		exec(`INSERT INTO most_tracking_source(tracking_id,item_native_id,ts,authenticated,method,finding) VALUES(?,?,?,1,?,?)`,
			row.id, it.NativeID, it.TS, trk.MethodRules, string(raw))
		origin, err := json.Marshal(store.TrackingOrigin{Source: "email", ItemID: it.ID, ConversationID: chat, NativeID: it.NativeID})
		check(err)
		_, err = c.Store.InsertItem(ctx, &store.Item{AccountID: nativeTracking, ConversationID: row.chat,
			NativeID: "trk/" + label, Kind: "tracking", EventType: "most.tracking", TS: it.TS, Payload: origin}, false)
		check(err)
		return it
	}
	const sender = "carrier@example.com"
	previousTime := clock.Add(-2 * time.Hour)
	newTime := clock.Add(-time.Hour)
	flight := trk.Details{Kind: trk.KindFlight, Status: trk.FlightScheduled, Airline: "AC", Number: "856", Date: "2026-12-12"}
	oldFlight := flight
	oldFlight.From.Gate = "C48"
	parcel := trk.Details{Kind: trk.KindDelivery, Status: trk.StageInTransit, Parcels: []trk.Parcel{{Carrier: "ups", Number: "1Z999AA10123456784"}}}
	oldParcel := parcel
	oldParcel.ExpectedDate = "2026-12-13"
	oldParcel.ExpectedTS = time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC).UnixMilli()
	knownWindow := oldParcel
	knownWindow.ExpectedEnd = oldParcel.ExpectedTS + int64(time.Hour/time.Millisecond)

	makeCorrection := func(label string, prior, base trk.Details, account, from, auth, priorAuth, text string, ts time.Time) (tracked, *store.Item) {
		t.Helper()
		row := newTracked(label, prior)
		addSource(row, prior, label+"-old", mail, sender, priorAuth, "", previousTime)
		return row, addSource(row, base, label+"-new", account, from, auth, text, ts)
	}
	gate, gateMail := makeCorrection("gate", oldFlight, flight, mail, sender, "pass", "pass", "Departure gate: D33", newTime)
	day, dayMail := makeCorrection("day", oldParcel, parcel, mail, sender, "pass", "pass", "Expected at your address: 2026-12-14", newTime)
	race, raceMail := makeCorrection("race", oldFlight, flight, mail, sender, "pass", "pass", "Departure gate: A13", newTime)
	terminalParcel, terminalDayMail := makeCorrection("terminal-parcel", oldParcel, parcel, mail, sender, "pass", "pass",
		"Expected at your address: 2026-12-14", newTime)
	terminalFlight, terminalGateMail := makeCorrection("terminal-flight", oldFlight, flight, mail, sender, "pass", "pass",
		"Departure gate: A13", newTime)
	expected := map[int64]string{gateMail.ID: "C48", dayMail.ID: "2026-12-13", raceMail.ID: "C48",
		terminalDayMail.ID: "2026-12-13", terminalGateMail.ID: "C48"}
	candidates := []*store.Item{gateMail, dayMail, raceMail, terminalDayMail, terminalGateMail}
	for _, bad := range []struct {
		name, account, from, auth, priorAuth, text string
		ts                                         time.Time
	}{
		{"old", mail, sender, "pass", "pass", "Departure gate: D33", previousTime.Add(-time.Minute)},
		{"equal", mail, sender, "pass", "pass", "Departure gate: D33", previousTime},
		{"future", mail, sender, "pass", "pass", "Departure gate: D33", clock.Add(time.Minute)},
		{"sender", mail, "other@example.com", "pass", "pass", "Departure gate: D33", newTime},
		{"account", otherMail, sender, "pass", "pass", "Departure gate: D33", newTime},
		{"forged", mail, sender, "fail", "pass", "Departure gate: D33", newTime},
		{"old-forged", mail, sender, "pass", "fail", "Departure gate: D33", newTime},
		{"quoted", mail, sender, "pass", "pass", "On Friday, Someone wrote:\nDeparture gate: D33", newTime},
		{"contradictory", mail, sender, "pass", "pass", "Departure gate: C12\nDeparture gate: D33", newTime},
		{"unchanged", mail, sender, "pass", "pass", "Departure gate: C48", newTime},
	} {
		_, it := makeCorrection(bad.name, oldFlight, flight, bad.account, bad.from, bad.auth, bad.priorAuth, bad.text, bad.ts)
		candidates = append(candidates, it)
	}
	_, rangeMail := makeCorrection("range", knownWindow, parcel, mail, sender, "pass", "pass", "Expected at your address: 2026-12-14", newTime)
	candidates = append(candidates, rangeMail)
	timed := oldParcel
	timed.ExpectedDate = ""
	timed.ExpectedTS += int64(90 * time.Minute / time.Millisecond)
	_, timedMail := makeCorrection("timed", timed, parcel, mail, sender, "pass", "pass", "Expected at your address: 2026-12-14", newTime)
	candidates = append(candidates, timedMail)
	conflict, conflictMail := makeCorrection("conflict", oldFlight, flight, mail, sender, "pass", "pass", "Departure gate: D33", newTime)
	different := oldFlight
	different.From.Gate = "E21"
	addSource(conflict, different, "conflicting-first-event", mail, sender, "pass", "", previousTime)
	candidates = append(candidates, conflictMail)

	members, err := c.Store.LoadMembership(ctx)
	check(err)
	assertHeld := func(it *store.Item) {
		t.Helper()
		observation, _, err := c.analyzerTrackingObservation(ctx, c.Store, members, store.GlobalProfile, it)
		check(err)
		if observation != nil {
			t.Fatalf("unproven mailbox order offered a correction for fixture %d", it.ID)
		}
	}
	for _, test := range []struct {
		label   string
		receipt *gmail.AttachmentSource
	}{
		{"reordered-date", &gmail.AttachmentSource{Mailbox: originalMailbox, UID: 2, UIDValidity: mailboxGeneration}},
		{"renumbered", &gmail.AttachmentSource{Mailbox: originalMailbox, UID: 999, UIDValidity: mailboxGeneration + 1}},
		{"wrong-mailbox", &gmail.AttachmentSource{Mailbox: "INBOX", UID: 999, UIDValidity: mailboxGeneration}},
		{"legacy-unknown", nil},
	} {
		_, it := makeCorrection(test.label, oldFlight, flight, mail, sender, "pass", "pass", "Departure gate: D33", newTime)
		payload, err := gmail.DecodePayload(it.Payload)
		check(err)
		payload.AttachmentSource = test.receipt
		// These mutable sync pointers always look current; chronology must use the original fetch.
		payload.UID, payload.UIDValidity = 9999, mailboxGeneration
		raw, err := json.Marshal(payload)
		check(err)
		check(c.Store.SetItemPayload(ctx, it.ID, raw))
		it.Payload = raw
		assertHeld(it)
	}
	reordered, reorderedMail := makeCorrection("reordered-automatic", oldFlight, flight, mail, sender, "pass", "pass",
		"Departure gate: D33", newTime)
	addSource(reordered, different, "later-append-older-date", mail, sender, "pass", "", previousTime.Add(-time.Minute))
	assertHeld(reorderedMail)

	for _, it := range candidates {
		cv, err := c.Store.GetConversation(ctx, it.ConversationID)
		check(err)
		check(c.enqueueAnalyzerItem(ctx, it, cv, false))
	}
	seen := make(map[int64]bool)
	check(c.runAnalyzerBatch(ctx, store.GlobalProfile, analyzerFake(func(_ context.Context, rows []analyzerCandidate) ([]analyzerProposal, error) {
		decisions := make([]analyzerProposal, 0, len(rows))
		for _, row := range rows {
			current, allowed := expected[row.Ref]
			if (row.Tracking != nil) != allowed || allowed && row.Tracking.Current != current {
				t.Fatalf("incorrect correction eligibility for fixture %d", row.Ref)
			}
			decision := "noop"
			if allowed {
				decision = "tracking_update"
			}
			seen[row.Ref] = true
			decisions = append(decisions, analyzerProposal{Ref: row.Ref, Decision: decision})
		}
		return decisions, nil
	}), true))
	if len(seen) != len(candidates) {
		t.Fatalf("exercised %d candidates of %d", len(seen), len(candidates))
	}
	reviews, err := c.readAnalyzerReviews(ctx, store.GlobalProfile)
	check(err)
	if len(reviews) != len(expected) {
		t.Fatalf("got %d corrections, want %d", len(reviews), len(expected))
	}
	byID := make(map[int64]analyzerReviewView)
	for _, review := range reviews {
		byID[review.ItemID] = review
	}
	if byID[gateMail.ID].Progress != "Departure gate: C48 → D33" ||
		byID[dayMail.ID].Progress != "Expected delivery: 2026-12-13 → 2026-12-14" {
		t.Fatal("review did not distinguish the prior and proposed value")
	}
	accept := func(id int64) error {
		t.Helper()
		_, err := callInboxFollowupFixture(t, c, "analyzer.resolve", map[string]any{"profile_id": store.GlobalProfile,
			"item_id": id, "review_revision": byID[id].ReviewRevision, "text": "accept"})
		return err
	}
	addSource(race, different, "late-confirmed-gate", mail, sender, "pass", "", clock)
	if err := accept(raceMail.ID); !errors.Is(err, store.ErrAnalyzerReviewChanged) {
		t.Fatalf("newer evidence was ignored before card recompute: %v", err)
	}
	for _, change := range []struct {
		row     tracked
		item    *store.Item
		native  string
		finding trk.Finding
	}{
		{terminalParcel, terminalDayMail, trk.MarkedDeliveredSource, trk.MarkedDelivered(clock.UnixMilli())},
		{terminalFlight, terminalGateMail, "svc/fixture/final", trk.Finding{Method: "service",
			Details: trk.Details{Kind: trk.KindFlight, Status: trk.FlightDeparted}}},
	} {
		raw, err := json.Marshal(change.finding)
		check(err)
		exec(`INSERT INTO most_tracking_source(tracking_id,item_native_id,ts,authenticated,method,finding) VALUES(?,?,?,1,?,?)`,
			change.row.id, change.native, clock.UnixMilli(), change.finding.Method, string(raw))
		if err := accept(change.item.ID); !errors.Is(err, store.ErrAnalyzerReviewChanged) {
			t.Fatalf("terminal source without a field did not invalidate acceptance: %v", err)
		}
	}

	for _, tc := range []struct {
		item       int64
		row        tracked
		key, value string
	}{{gateMail.ID, gate, "$.from.gate", "D33"}, {dayMail.ID, day, "$.expected_date", "2026-12-14"}} {
		check(accept(tc.item))
		if err := accept(tc.item); !errors.Is(err, store.ErrAnalyzerReviewChanged) {
			t.Fatalf("accepted correction replayed: %v", err)
		}
		// The timer's archive pass uses the same clock as the correction. The reviewed
		// flight's now-populated window is still in the future on that clock.
		c.tracking.ArchivePass(ctx)
		var value string
		var nextPoll, reviewCount int
		check(c.Store.DB.QueryRowContext(ctx, `SELECT json_extract(card,?),next_poll_ts FROM most_tracking WHERE id=?`,
			tc.key, tc.row.id).Scan(&value, &nextPoll))
		check(c.Store.DB.QueryRowContext(ctx, `SELECT count(*) FROM most_tracking_source WHERE tracking_id=? AND method=?`,
			tc.row.id, trk.MethodReviewed).Scan(&reviewCount))
		if value != tc.value || nextPoll != analyzerTrackingKeptPoll || reviewCount != 1 {
			t.Fatalf("approved correction %s: value=%q want=%q, next poll=%d want=%d, review sources=%d want=1",
				tc.key, value, tc.value, nextPoll, analyzerTrackingKeptPoll, reviewCount)
		}
	}
}

func TestAnalyzerTrackingCorrectionUsesVersionedPromptAndSameTypedDecision(t *testing.T) {
	old := []analyzerCandidate{{Ref: 1, Tracking: &analyzerTrackingObservation{Kind: trk.KindFlight,
		Missing: trk.MissingFact{Field: "departure_gate", Value: "D33"}}}}
	corrected := []analyzerCandidate{{Ref: 1, Tracking: &analyzerTrackingObservation{Kind: trk.KindFlight, Current: "C48",
		Missing: trk.MissingFact{Field: "departure_gate", Value: "D33"}}}}
	if analyzerArrivalTemplate(old) != analyzerTrackingTemplate || analyzerArrivalTemplate(corrected) != analyzerTrackingCorrectionTemplate {
		t.Fatal("changed the historical prompt or failed to version the correction")
	}
	prompt, err := analyzerRuntimePrompt(corrected)
	if err != nil || !strings.Contains(prompt, `"current":"C48"`) || !strings.Contains(prompt, "confirmed value") {
		t.Fatalf("missing verified previous value from typed prompt: %v", err)
	}
	if _, err := decodeAnalyzerRuntimeOutput(corrected, `[{"ref":1,"decision":"tracking_update"}]`); err != nil {
		t.Fatal(err)
	}
	if _, err := decodeAnalyzerRuntimeOutput(corrected, `[{"ref":1,"decision":"tracking_update","gate":"Z44"}]`); !errors.Is(err, errAnalyzerInvalidOutput) {
		t.Fatal("correction accepted a model-provided value")
	}
}
