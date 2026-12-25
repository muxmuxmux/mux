package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestInboxFollowupMigration66PreservesLegacyThread(t *testing.T) {
	for _, prior := range []int{64, 65} {
		t.Run(map[int]string{64: "v64", 65: "v65"}[prior], func(t *testing.T) {
			ctx := t.Context()
			template, err := SchemaTemplate(ctx, prior)
			if err != nil {
				t.Fatal(err)
			}
			defer template.Close()
			earlier := `{"title":"Fixture","status":"open","progress":"earlier progress","due_ts":12,"closed_ts":0,"sources":[]}`
			current := `{"title":"Fixture","status":"waiting","progress":"private old detail","due_ts":24,"closed_ts":0,"sources":[]}`
			if _, err = template.ExecContext(ctx, `INSERT INTO most_inbox_followup(id,profile_id,revision,activity_ts,closed_ts,title,progress,snapshot)
    VALUES (17,'global',2,10,0,'Fixture','private old detail',?);
    INSERT INTO most_inbox_followup_history VALUES(17,1,5,'Created follow-up',?),(17,2,10,'Updated progress',?)`, current, earlier, current); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "prior.db")
			if _, err = template.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				db, err := sql.Open("sqlite3", "file:"+path+"?_foreign_keys=on")
				if err != nil {
					t.Fatal(err)
				}
				s := New(db)
				if err = s.Upgrade(ctx); err != nil {
					db.Close()
					t.Fatal(err)
				}
				wantVersion := CurrentSchemaVersion()
				var version int
				var snapshot, integrity string
				if err = db.QueryRow("SELECT version,(SELECT snapshot FROM most_inbox_followup WHERE id=17) FROM most_version").Scan(&version, &snapshot); err != nil || version != wantVersion || snapshot != current {
					t.Fatalf("migration changed revision/snapshot: version=%d err=%v", version, err)
				}
				f, err := s.InboxFollowup(ctx, GlobalProfile, 17)
				if err != nil || f.Summary != "" || f.Progress != "private old detail" || f.Status != "waiting" || f.DueTS != 24 || f.Revision != 2 {
					t.Fatalf("legacy state: %+v %v", f, err)
				}
				cursor, entries, err := s.InboxFollowupTimeline(ctx, GlobalProfile, 17, 2, 10)
				if err != nil || len(entries) != 2 || cursor != entries[0].Sequence || entries[0].Text != "Updated progress" {
					t.Fatalf("legacy timeline: cursor=%d %+v %v", cursor, entries, err)
				}
				undo, ok, err := s.InboxFollowupUndoState(ctx, GlobalProfile, 17, 2)
				if err != nil || !ok || undo.Progress != "earlier progress" {
					t.Fatalf("legacy undo: %+v %v", undo, err)
				}
				if err = db.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
					t.Fatalf("integrity: %v %v", integrity, err)
				}
				rows, err := db.Query("PRAGMA foreign_key_check")
				if err != nil {
					t.Fatal(err)
				}
				if rows.Next() {
					t.Fatal("foreign key violation")
				}
				rows.Close()
				db.Close()
			}
		})
	}
}

func TestInboxFollowupTriggerLeaseAndTimeline(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	f, err := s.SaveInboxFollowup(ctx, GlobalProfile, InboxFollowup{InboxFollowupState: InboxFollowupState{Title: "Fixture", Status: "open"}}, 10, "Created")
	if err != nil {
		t.Fatal(err)
	}
	t1, err := s.SaveInboxFollowupTrigger(ctx, GlobalProfile, f.ID, f.Revision, 11, InboxFollowupTrigger{Kind: "alarm", Enabled: true, AlarmAt: 30}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveInboxFollowupTrigger(ctx, GlobalProfile, f.ID, f.Revision, 12, t1, true); !errors.Is(err, ErrInboxFollowupRevision) {
		t.Fatalf("stale parent revision: %v", err)
	}
	next, err := s.NextInboxFollowupAlarm(ctx, GlobalProfile, 20)
	if err != nil || next != 30 {
		t.Fatalf("future alarm: %d %v", next, err)
	}
	next, err = s.NextInboxFollowupAlarm(ctx, GlobalProfile, 31)
	if err != nil || next != 0 {
		t.Fatalf("overdue alarm scheduled twice: %d %v", next, err)
	}
	due, err := s.InboxFollowupDueTriggers(ctx, GlobalProfile, 31, 5)
	if err != nil || len(due) != 1 || due[0].ID != t1.ID {
		t.Fatalf("overdue trigger %+v %v", due, err)
	}
	run := InboxFollowupRun{Profile: GlobalProfile, FollowupID: f.ID, FollowupRevision: f.Revision + 1, TriggerID: t1.ID, TriggerRevision: t1.Revision, SourceKey: "alarm:30", OccurrenceTS: 30}
	if ok, err := s.EnqueueInboxFollowupRun(ctx, run); err != nil || !ok {
		t.Fatalf("enqueue: %v %v", ok, err)
	}
	if ok, err := s.EnqueueInboxFollowupRun(ctx, run); err != nil || ok {
		t.Fatalf("replay enqueue: %v %v", ok, err)
	}
	jobs, err := s.ClaimInboxFollowupRuns(ctx, GlobalProfile, "first", 30, 40, 5)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("claim: %+v %v", jobs, err)
	}
	jobs, err = s.ClaimInboxFollowupRuns(ctx, GlobalProfile, "second", 40, 60, 5)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("claim recovery: %+v %v", jobs, err)
	}
	entry := InboxFollowupEntry{Revision: run.FollowupRevision, TS: 41, Kind: "outcome", Operation: "alarm:30:outcome", Reason: "Relevant update", Result: "Needs review", Status: "staged"}
	if _, err = s.CompleteInboxFollowupRun(ctx, GlobalProfile, jobs[0].ID, "first", 41, entry); !errors.Is(err, ErrInboxFollowupRevision) {
		t.Fatalf("expired worker completed: %v", err)
	}
	seq, err := s.CompleteInboxFollowupRun(ctx, GlobalProfile, jobs[0].ID, "second", 41, entry)
	if err != nil || seq == 0 {
		t.Fatalf("complete: %d %v", seq, err)
	}
	if same, err := s.AppendInboxFollowupTimeline(ctx, GlobalProfile, f.ID, entry); err != nil || same != seq {
		t.Fatalf("append replay: %d %v", same, err)
	}
	entry.Result = "conflicting replay"
	if _, err = s.AppendInboxFollowupTimeline(ctx, GlobalProfile, f.ID, entry); !errors.Is(err, ErrInboxFollowupRevision) {
		t.Fatalf("operation reused: %v", err)
	}
	if err = s.MarkInboxFollowupRead(ctx, GlobalProfile, f.ID, seq-1); err != nil {
		t.Fatal(err)
	}
	cursor, thread, err := s.InboxFollowupTimeline(ctx, GlobalProfile, f.ID, run.FollowupRevision, 10)
	if err != nil || len(thread) != 3 || cursor >= seq || thread[0].Sequence != seq || thread[0].Result != "Needs review" {
		t.Fatalf("chronological replay: cursor=%d %+v %v", cursor, thread, err)
	}
	jobs, err = s.ClaimInboxFollowupRuns(ctx, GlobalProfile, "third", 61, 70, 5)
	if err != nil || len(jobs) != 0 {
		t.Fatalf("completed claim replayed: %+v %v", jobs, err)
	}
}

func TestInboxFollowupTimelineRetainsFullEvidenceScope(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	f, err := s.SaveInboxFollowup(ctx, GlobalProfile, InboxFollowup{
		InboxFollowupState: InboxFollowupState{Title: "Fixture", Status: "open"},
	}, 10, "Created")
	if err != nil {
		t.Fatal(err)
	}
	entry := InboxFollowupEntry{Kind: "assistant", Operation: "fixture-turn:reply", TS: 11, Revision: f.Revision}
	for i := int64(1); i <= InboxFollowupEntryLinkLimit; i++ {
		entry.Links = append(entry.Links, InboxFollowupLink{Kind: "chat", ID: i, Anchor: "fixture"})
	}
	seq, err := s.AppendInboxFollowupTimeline(ctx, GlobalProfile, f.ID, entry)
	if err != nil {
		t.Fatal(err)
	}
	_, rows, err := s.InboxFollowupTimeline(ctx, GlobalProfile, f.ID, f.Revision, 1)
	if err != nil || len(rows) != 1 || rows[0].Sequence != seq || len(rows[0].Links) != InboxFollowupEntryLinkLimit {
		t.Fatalf("timeline did not retain full scope: %+v, %v", rows, err)
	}
	entry.Operation = "fixture-turn:oversized"
	entry.Links = append(entry.Links, InboxFollowupLink{Kind: "chat", ID: 49, Anchor: "fixture"})
	if _, err := s.AppendInboxFollowupTimeline(ctx, GlobalProfile, f.ID, entry); err == nil {
		t.Fatal("accepted evidence beyond configured bound")
	}
}

func TestInboxFollowupTimelineProjectsOnlySavedResolutionTransitions(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	row := InboxFollowup{InboxFollowupState: InboxFollowupState{Title: "Fixture"}}
	var err error
	for i, step := range []struct{ status, label string }{
		{"open", "Created"}, {"done", "Marked done"}, {"done", "Edited note"},
		{"open", "Reopened"}, {"dismissed", "Dismissed"}, {"open", "Reopened"}, {"done", "Synced from your device"},
	} {
		row.Status = step.status
		row.ClosedTS = 0
		if row.Status == "done" || row.Status == "dismissed" {
			row.ClosedTS = int64(i + 1)
		}
		row, err = s.SaveInboxFollowup(ctx, GlobalProfile, row, int64(i+1), step.label)
		if err != nil {
			t.Fatal(err)
		}
	}
	_, entries, err := s.InboxFollowupTimeline(ctx, GlobalProfile, row.ID, row.Revision, 20)
	if err != nil || len(entries) != 7 {
		t.Fatalf("timeline count=%d, %v", len(entries), err)
	}
	for _, entry := range entries {
		resolved := entry.Revision == 2 || entry.Revision == 7
		if entry.Kind != "update" || (entry.Status == "matter_resolved") != resolved {
			t.Fatalf("unexpected resolution at revision %d: %q", entry.Revision, entry.Status)
		}
	}
	initiallyDone, err := s.SaveInboxFollowup(ctx, GlobalProfile, InboxFollowup{InboxFollowupState: InboxFollowupState{
		Title: "Already completed elsewhere", Status: "done", ClosedTS: 7,
	}}, 8, "Synced from your device")
	if err != nil {
		t.Fatal(err)
	}
	_, entries, err = s.InboxFollowupTimeline(ctx, GlobalProfile, initiallyDone.ID, initiallyDone.Revision, 20)
	if err != nil || len(entries) != 1 || entries[0].Status == "matter_resolved" {
		t.Fatalf("initially completed import invented a transition: count=%d, %v", len(entries), err)
	}
}

// An alarm set outside its own window never fires, so it does not take the place of one that does.
func TestDueFollowupTriggersLeaveOutAlarmsOutsideTheirWindow(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	f, err := s.SaveInboxFollowup(ctx, GlobalProfile, InboxFollowup{InboxFollowupState: InboxFollowupState{Title: "Fixture", Status: "open"}}, 10, "Created")
	if err != nil {
		t.Fatal(err)
	}
	var valid int64
	for i, trigger := range []InboxFollowupTrigger{
		{Kind: "alarm", Enabled: true, AlarmAt: 20, StartsAt: 25},
		{Kind: "alarm", Enabled: true, AlarmAt: 30, StartsAt: 30, ExpiresAt: 90},
	} {
		saved, err := s.SaveInboxFollowupTrigger(ctx, GlobalProfile, f.ID, f.Revision+int64(i), 11, trigger, false)
		if err != nil {
			t.Fatal(err)
		}
		valid = saved.ID
	}
	due, err := s.InboxFollowupDueTriggers(ctx, GlobalProfile, 40, 1)
	if err != nil || len(due) != 1 || due[0].ID != valid {
		t.Fatalf("due triggers = %+v, %v; want %d", due, err, valid)
	}
}
