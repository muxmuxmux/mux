package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestInboxFollowupMigration63AndPersistence(t *testing.T) {
	ctx := t.Context()
	old, err := SchemaTemplate(ctx, 63)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if _, err := old.ExecContext(ctx, `INSERT INTO most_pref(scope,key,value,updated_ts) VALUES ('','fixture','retained',1)`); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "copy.db")
	if _, err := old.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		t.Fatal(err)
	}
	open := func() (*sql.DB, *Store) {
		t.Helper()
		db, err := sql.Open("sqlite3", "file:"+path+"?_foreign_keys=on")
		if err != nil {
			t.Fatal(err)
		}
		return db, New(db)
	}
	db, s := open()
	for range 2 {
		if err := s.Upgrade(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var version int
	var retained, integrity string
	if err := db.QueryRowContext(ctx, `SELECT version,(SELECT value FROM most_pref WHERE key='fixture') FROM most_version`).Scan(&version, &retained); err != nil || version != CurrentSchemaVersion() || retained != "retained" {
		t.Fatalf("upgrade: %d %q %v", version, retained, err)
	}
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity: %q %v", integrity, err)
	}
	profile, err := s.CreateProfile(ctx, "Fixture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetPref(ctx, "", "profile.active", profile.ID); err != nil {
		t.Fatal(err)
	}
	f, err := s.SaveInboxFollowup(ctx, profile.ID, InboxFollowup{InboxFollowupState: InboxFollowupState{Title: "Fixture", Status: "open"}}, 100, "Created follow-up")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, s = open()
	defer db.Close()
	read, err := s.InboxFollowup(ctx, profile.ID, f.ID)
	if err != nil || read.Title != "Fixture" || read.Revision != 1 {
		t.Fatalf("reopen: %+v %v", read, err)
	}
	if err := s.DeleteProfile(ctx, profile.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InboxFollowup(ctx, profile.ID, f.ID); !errors.Is(err, ErrInboxFollowupMissing) {
		t.Fatalf("deleted profile retained row: %v", err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM most_inbox_followup_history").Scan(&count); err != nil || count != 0 {
		t.Fatalf("deleted history: %d %v", count, err)
	}
}
