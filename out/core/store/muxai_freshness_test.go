package store

import (
	"context"
	"testing"
	"time"
)

func TestPersonalInstructionEvaluationsAreSparseAndRevisionFenced(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	text, phrase := "Use a checklist.", "fixture"
	row, err := s.EditPersonalInstruction(ctx, GlobalProfile, PersonalInstructionEdit{Text: &text, Contains: &phrase}, false)
	if err != nil {
		t.Fatal(err)
	}
	first := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC).UnixMilli()
	eval := PersonalInstructionEvaluation{ID: row.ID, Revision: row.Revision}
	record := func(now int64, wantChange bool) {
		t.Helper()
		changed, err := s.RecordPersonalInstructionEvaluations(ctx, GlobalProfile, now, []PersonalInstructionEvaluation{eval})
		if err != nil || changed != wantChange {
			t.Fatalf("observe at %d, changed=%t want=%t err=%v", now, changed, wantChange, err)
		}
	}
	record(first, true)
	record(first+1, false)
	eval.Matched = true
	record(first+2, true)
	record(first+3, false)
	record(first-1, false)
	rows, observed, err := s.PersonalInstructionsWithFreshness(ctx, GlobalProfile)
	if err != nil || len(rows) != 1 || rows[0].Revision != row.Revision ||
		observed[row.ID] != (PersonalInstructionObservation{FirstEvaluation: first, LastEvaluation: first + 2, LastMatch: first + 2}) {
		t.Fatalf("unexpected observation: %+v, %v", observed, err)
	}
	nextText := "Use a short checklist."
	if _, err := s.EditPersonalInstruction(ctx, GlobalProfile, PersonalInstructionEdit{ID: row.ID, Revision: row.Revision, Text: &nextText}, false); err != nil {
		t.Fatal(err)
	}
	record(first+personalInstructionObservationInterval+10, false)
	_, observed, err = s.PersonalInstructionsWithFreshness(ctx, GlobalProfile)
	if err != nil || len(observed) != 0 {
		t.Fatalf("profile retained freshness from an old revision: %+v, %v", observed, err)
	}
}
