package store

import (
	"errors"
	"strings"
	"testing"

	"most/core/followupsync"
)

func TestFollowupSyncReplicatesBothWaysMergesOfflineAndRejectsReplayEffects(t *testing.T) {
	ctx := t.Context()
	a, b, c := openTest(t), openTest(t), openTest(t)
	aID, bID, cID := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	save := func(s *Store, f InboxFollowup, timestamp int64) InboxFollowup {
		t.Helper()
		got, err := s.SaveInboxFollowup(ctx, GlobalProfile, f, timestamp, "Fixture edit")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	find := func(s *Store, title string) InboxFollowup {
		t.Helper()
		for _, past := range []bool{false, true} {
			rows, err := s.InboxFollowups(ctx, GlobalProfile, past, "", 0, 0, 24)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range rows {
				if f.Title == title {
					return f
				}
			}
		}
		t.Fatalf("missing synced Follow-up %q", title)
		return InboxFollowup{}
	}
	const baseNotes = "Review the fictional project"
	aOriginal := save(a, InboxFollowup{InboxFollowupState: InboxFollowupState{Title: "A original", Status: "open", Progress: "Started", Content: baseNotes}}, 100)
	save(b, InboxFollowup{InboxFollowupState: InboxFollowupState{Title: "B original", Status: "open"}}, 101)
	if _, err := a.FollowupSyncRequest(ctx, aID, bID); !errors.Is(err, ErrFollowupSyncDisabled) {
		t.Fatalf("disabled pairing supplied a dataset: %v", err)
	}
	for _, grant := range []struct {
		store  *Store
		device string
		peer   string
	}{{a, aID, bID}, {b, bID, aID}, {a, aID, cID}, {c, cID, aID}} {
		if err := grant.store.SetFollowupSync(ctx, grant.device, grant.peer, aID, true); err != nil {
			t.Fatal(err)
		}
	}
	pull := func(receiver, sender *Store, receiverID, senderID string) {
		t.Helper()
		request, err := receiver.FollowupSyncRequest(ctx, receiverID, senderID)
		if err != nil {
			t.Fatal(err)
		}
		page, err := sender.FollowupSyncExport(ctx, senderID, receiverID, request)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = receiver.FollowupSyncApply(ctx, receiverID, senderID, page, 140); err != nil {
			t.Fatal(err)
		}
		if repeated, err := receiver.FollowupSyncApply(ctx, receiverID, senderID, page, 141); err != nil || len(repeated) != 0 {
			t.Fatalf("replay repeated projection: %d, %v", len(repeated), err)
		}
	}
	pull(a, b, aID, bID)
	pull(b, a, bID, aID)
	pull(c, a, cID, aID)
	for _, s := range []*Store{a, b, c} {
		find(s, "A original")
		find(s, "B original")
	}
	aDraft, bDraft := find(a, "A original"), find(b, "A original")
	if aDraft.ID != aOriginal.ID || bDraft.ID == aDraft.ID {
		t.Fatal("replication overwrote a local row ID or reused a remote local ID")
	}
	aDraft.Summary = "Offline Mac summary"
	bDraft.DueTS = 1800000000000
	aDraft = save(a, aDraft, 150)
	bDraft = save(b, bDraft, 151)
	aDraft.Progress = "Mac's original progress"
	bDraft.Progress = "Phone's original progress"
	save(a, aDraft, 155)
	save(b, bDraft, 156)
	pull(a, b, aID, bID)
	pull(c, a, cID, aID)
	pull(b, a, bID, aID)
	var stableConflict string
	for _, s := range []*Store{a, b, c} {
		merged := find(s, "A original")
		if merged.DueTS != 1800000000000 || merged.Summary != "Offline Mac summary" || merged.Status != "open" {
			t.Fatal("offline edit lost a disjoint change")
		}
		conflicts, err := s.FollowupSyncConflicts(ctx, GlobalProfile, merged.ID)
		if err != nil || len(conflicts) != 1 || len(conflicts[0].Variants) != 2 {
			t.Fatalf("replica lost conflicting originals: %v", err)
		}
		if stableConflict == "" {
			stableConflict = conflicts[0].ID
		} else if stableConflict != conflicts[0].ID {
			t.Fatal("replicas disagreed about the stable conflict identity")
		}
	}
	if attempt, err := b.ClaimFollowupSyncReview(ctx, bID); err != nil || attempt != nil {
		t.Fatalf("companion claimed the coordinator's model attempt: %v", err)
	}
	attempt, err := a.ClaimFollowupSyncReview(ctx, aID)
	if err != nil || attempt == nil || attempt.Conflict.ID != stableConflict {
		t.Fatalf("coordinator did not claim exact conflict: %v", err)
	}
	if duplicate, err := a.ClaimFollowupSyncReview(ctx, aID); err != nil || duplicate != nil {
		t.Fatalf("unfinished durable invocation was claimed twice: %v", err)
	}
	proposal := followupsync.Review{Conflict: stableConflict, Field: followupsync.Progress, Outcome: followupsync.ReviewProposed, Text: "Merged progress"}
	if err := a.FinishFollowupSyncReview(ctx, aID, attempt.FollowupID, proposal, 157); err != nil {
		t.Fatal(err)
	}
	if err := a.FinishFollowupSyncReview(ctx, aID, attempt.FollowupID, proposal, 158); !errors.Is(err, ErrFollowupSyncConflictChanged) {
		t.Fatalf("terminal model receipt was replaced: %v", err)
	}
	pull(b, a, bID, aID)
	pull(c, a, cID, aID)
	for _, s := range []*Store{a, b, c} {
		f := find(s, "A original")
		receipt, err := s.FollowupSyncReview(ctx, f.ID, stableConflict)
		if err != nil || receipt != proposal || f.Progress == proposal.Text {
			t.Fatalf("advisory proposal was missing or auto-applied: %v", err)
		}
	}
	companion := find(b, "A original")
	if _, err := b.ResolveFollowupSyncConflict(ctx, companion.ID, stableConflict, followupsync.Value{Text: "invented"}, 160); !errors.Is(err, ErrFollowupSyncConflictChanged) {
		t.Fatalf("selection accepted a value outside the reviewed choices: %v", err)
	}
	resolved, err := b.ResolveFollowupSyncConflict(ctx, companion.ID, stableConflict, followupsync.Value{Text: proposal.Text}, 161)
	if err != nil || resolved.Progress != proposal.Text {
		t.Fatalf("companion did not apply the exact proposal: %v", err)
	}
	if _, err := b.ResolveFollowupSyncConflict(ctx, companion.ID, stableConflict, followupsync.Value{Text: "Phone's original progress"}, 162); !errors.Is(err, ErrFollowupSyncConflictChanged) {
		t.Fatalf("stale conflict selection overwrote resolution: %v", err)
	}
	const first = "Read the briefing"
	const second = "Checked the references"
	aAppend := find(a, "A original")
	aAppend.Content = baseNotes + "\n\n" + first
	resolved.Content = baseNotes + "\n\n" + second
	save(a, aAppend, 163)
	save(b, resolved, 164)
	pull(a, b, aID, bID)
	approval, err := a.ClaimFollowupSyncReview(ctx, aID)
	if err != nil || approval == nil || approval.Conflict.Field != followupsync.Content {
		t.Fatalf("model did not claim the exact append conflict: %v", err)
	}
	lossless := followupsync.Review{Conflict: approval.Conflict.ID, Field: followupsync.Content,
		Outcome: followupsync.ReviewProposed, Text: baseNotes + "\n\n" + second + "\n\n" + first}
	if err := a.FinishFollowupSyncReview(ctx, aID, approval.FollowupID, lossless, 165); err != nil {
		t.Fatal(err)
	}
	pull(b, a, bID, aID)
	pull(c, a, cID, aID)
	for _, s := range []*Store{a, b, c} {
		f := find(s, "A original")
		receipt, err := s.FollowupSyncReview(ctx, f.ID, lossless.Conflict)
		if err != nil || receipt.Outcome != followupsync.ReviewApplied || f.Content != lossless.Text || f.Status != "open" {
			t.Fatalf("lossless composition or its receipt did not replicate: %v", err)
		}
	}
	afterAuto := find(a, "A original")
	prior, found, err := a.InboxFollowupUndoState(ctx, GlobalProfile, afterAuto.ID, afterAuto.Revision)
	if err != nil || !found || prior.Content != aAppend.Content && prior.Content != resolved.Content {
		t.Fatalf("automatic reconciliation did not retain the previous version for undo: %v", err)
	}
	afterAuto.InboxFollowupState = prior
	save(a, afterAuto, 166)
	pull(b, a, bID, aID)
	if find(b, "A original").Content != prior.Content {
		t.Fatal("explicit undo of automatic text reconciliation did not replicate")
	}
	offlineOriginal := find(a, "A original")
	offlineOriginal.Content = "Substantive offline note"
	save(a, offlineOriginal, 167)
	resolved = find(b, "A original")
	resolved.Status, resolved.ClosedTS = "dismissed", 168
	save(b, resolved, 168)
	pull(a, b, aID, bID)
	pull(c, a, cID, aID)
	pull(b, a, bID, aID)
	for _, s := range []*Store{a, b, c} {
		f := find(s, "A original")
		conflicts, err := s.FollowupSyncConflicts(ctx, GlobalProfile, f.ID)
		if err != nil || len(conflicts) != 0 || f.Progress != proposal.Text || f.Content != "Substantive offline note" || f.Status != "dismissed" || f.ClosedTS != 168 {
			t.Fatalf("synced resolution lost offline text or resurrected the closed Follow-up: %v", err)
		}
	}
	if _, err := b.FollowupSyncRequest(ctx, bID, cID); err == nil {
		t.Fatal("companion exposed its synced operations transitively")
	}
}

func TestFollowupSyncUpgradePreservesLegacyHistoryAndFailsClosed(t *testing.T) {
	ctx := t.Context()
	s := openTestAt(t, 71)
	old, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	previous, err := writeInboxFollowupTx(ctx, old, GlobalProfile, InboxFollowup{
		InboxFollowupState: InboxFollowupState{Title: "Existing Follow-up", Status: "done", ClosedTS: 100},
	}, 100, "Historical fixture")
	if err != nil {
		_ = old.Rollback()
		t.Fatal(err)
	}
	if err := old.Commit(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = s.Upgrade(ctx); err != nil {
			t.Fatal(err)
		}
	}
	actual, err := s.InboxFollowup(ctx, GlobalProfile, previous.ID)
	if err != nil || actual.Status != previous.Status || actual.ClosedTS != previous.ClosedTS || actual.Revision != previous.Revision {
		t.Fatalf("Store upgrade altered an existing Follow-up: %v", err)
	}
	var integrity string
	if err := s.DB.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("Store upgrade integrity: %q, %v", integrity, err)
	}
	device, peer := strings.Repeat("a", 64), strings.Repeat("b", 64)
	if err := s.SetFollowupSync(ctx, device, peer, device, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFollowupSync(ctx, device, peer, peer, true); !errors.Is(err, ErrFollowupSyncScope) {
		t.Fatalf("conflicting coordinator choice changed a durable grant: %v", err)
	}
	if err := s.SetFollowupSync(ctx, device, peer, "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FollowupSyncGrant(ctx, device, peer); !errors.Is(err, ErrFollowupSyncDisabled) {
		t.Fatalf("disabled scope remained available: %v", err)
	}
}

func TestFollowupSyncWithholdsUnverifiedSourcesAndLocalAutomation(t *testing.T) {
	ctx := t.Context()
	s := openTest(t)
	device, peer := strings.Repeat("a", 64), strings.Repeat("b", 64)
	if err := s.SetFollowupSync(ctx, device, peer, device, true); err != nil {
		t.Fatal(err)
	}
	localMedia := &InboxFollowupAvatar{Kind: "emoji", Value: "⭐"}
	for _, state := range []InboxFollowupState{
		{Title: "Eligible fictional note", Status: "open", Avatar: localMedia},
		{Title: "Unverified source text", Status: "open", Sources: []InboxFollowupSource{{ConversationID: 9001, ItemID: 9002}}},
	} {
		if _, err := s.SaveInboxFollowup(ctx, GlobalProfile, InboxFollowup{InboxFollowupState: state}, 100, "Fixture"); err != nil {
			t.Fatal(err)
		}
	}
	page, err := s.FollowupSyncExport(ctx, device, peer, followupsync.Request{Version: 1, Coordinator: device})
	if err != nil || len(page.Changes) != 1 {
		t.Fatalf("source verification selected wrong Follow-ups: %v", err)
	}
	operation, err := followupsync.Decode(page.Changes[0].Operation)
	if err != nil || operation.Patch[followupsync.Title].Text != "Eligible fictional note" ||
		strings.Contains(string(page.Changes[0].Operation), "avatar") || strings.Contains(string(page.Changes[0].Operation), "Unverified source text") {
		t.Fatalf("projected state included local metadata or unverified evidence: %v", err)
	}
}

func TestFollowupSyncDefaultDoesNotResetExistingStream(t *testing.T) {
	ctx := t.Context()
	s := openTest(t)
	device, peer := strings.Repeat("a", 64), strings.Repeat("b", 64)
	if err := s.SetFollowupSync(ctx, device, peer, peer, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE most_followup_sync_peer SET generation=?,cursor=7 WHERE peer=?`, strings.Repeat("c", 32), peer); err != nil {
		t.Fatal(err)
	}
	before, err := s.FollowupSyncRequest(ctx, device, peer)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.EnableFollowupSyncDefault(ctx, device, peer, peer); err != nil {
		t.Fatal(err)
	}
	if err := s.EnableFollowupSyncDefault(ctx, device, peer, device); !errors.Is(err, ErrFollowupSyncScope) {
		t.Fatalf("default replaced a committed coordinator: %v", err)
	}
	if after, err := s.FollowupSyncRequest(ctx, device, peer); err != nil || after != before {
		t.Fatalf("default sync moved an existing stream cursor or role: %v", err)
	}
}
