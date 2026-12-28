package store

import (
	"context"
	"errors"
	"testing"
)

func TestPersonalInstructionsAreProfileScopedAndRevisioned(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	profile, err := s.CreateProfile(ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	text, source, phrase := "Give a short checklist.", "email", "invoice"
	edit := PersonalInstructionEdit{Text: &text, Source: &source, Contains: &phrase}
	row, err := s.EditPersonalInstruction(ctx, GlobalProfile, edit, false)
	if err != nil || row.ID != 1 || row.Revision != 1 || !row.Enabled || row.Contains != phrase {
		t.Fatalf("create = %+v, %v", row, err)
	}
	if _, err := s.EditPersonalInstruction(ctx, profile.ID, edit, false); !errors.Is(err, ErrPersonalInstructionProfile) {
		t.Fatalf("inactive edit = %v", err)
	}
	disabled := false
	change := PersonalInstructionEdit{ID: row.ID, Revision: row.Revision, Enabled: &disabled}
	saved, err := s.EditPersonalInstruction(ctx, GlobalProfile, change, false)
	if err != nil || saved.Revision != 2 || saved.Enabled || saved.Contains != phrase {
		t.Fatalf("disable = %+v, %v", saved, err)
	}
	if _, err := s.EditPersonalInstruction(ctx, GlobalProfile, change, true); !errors.Is(err, ErrPersonalInstructionStale) {
		t.Fatalf("stale removal = %v", err)
	}
	if err := s.SetPref(ctx, "", "profile.active", profile.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.PersonalInstructions(ctx, profile.ID); err != nil || len(got) != 0 {
		t.Fatalf("profile inherited unrelated preferences: %+v, %v", got, err)
	}
	if _, err := s.EditPersonalInstruction(ctx, profile.ID, edit, false); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProfile(ctx, profile.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.PersonalInstructions(ctx, profile.ID); err != nil || len(got) != 0 {
		t.Fatalf("removed profile retained preferences: %+v, %v", got, err)
	}
	if err := s.SetPref(ctx, "", "profile.active", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EditPersonalInstruction(ctx, GlobalProfile, PersonalInstructionEdit{ID: saved.ID, Revision: saved.Revision}, true); err != nil {
		t.Fatal(err)
	}
	next, err := s.EditPersonalInstruction(ctx, GlobalProfile, edit, false)
	if err != nil || next.ID <= saved.ID {
		t.Fatalf("id reused after removal: %+v, %v", next, err)
	}
}
