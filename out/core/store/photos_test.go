package store

import (
	"context"
	"testing"
)

// Choosing another photo that cannot be stored keeps the previous choice.
func TestSetGroupPhotoKeepsTheChoiceOnError(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	natives := []string{"!group:most.local", "!member:most.local"}
	if err := s.SetGroupPhoto(ctx, natives, &PhotoChoice{Blob: "mxc://most.local/first"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`CREATE TRIGGER pref_insert_fails BEFORE INSERT ON most_pref
		BEGIN SELECT RAISE(ABORT, 'no space'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGroupPhoto(ctx, natives, &PhotoChoice{Blob: "mxc://most.local/second"}); err == nil {
		t.Fatal("the failed write was not reported")
	}
	if got, err := s.GroupPhoto(ctx, natives); err != nil || got == nil || got.Blob != "mxc://most.local/first" {
		t.Fatalf("photo = %+v, %v; want the first choice", got, err)
	}
}
