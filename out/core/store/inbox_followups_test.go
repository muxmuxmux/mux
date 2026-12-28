package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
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

// A query arrives lowercased with Unicode rules, so it must also find text whose capitals
// SQLite's lower() leaves alone.
func TestSearchInboxFollowupsFoldsNonASCIILetters(t *testing.T) {
	ctx := t.Context()
	s := openTest(t)
	save := func(ts int64, state InboxFollowupState) int64 {
		t.Helper()
		f, err := s.SaveInboxFollowup(ctx, GlobalProfile, InboxFollowup{InboxFollowupState: state}, ts, "Created follow-up")
		if err != nil {
			t.Fatal(err)
		}
		return f.ID
	}
	title := save(100, InboxFollowupState{Title: "Élan renewal", Status: "open"})
	progress := save(200, InboxFollowupState{Title: "Dinner", Status: "open", Progress: "Ask ZOË about the élan table"})
	content := save(300, InboxFollowupState{Title: "Transfer", Status: "open", Content: "ÜBERWEISUNG for the ÉLAN deposit"})
	summary := save(400, InboxFollowupState{Title: "Dessert", Status: "open", Summary: "Crème BRÛLÉE order"})
	closed := save(500, InboxFollowupState{Title: "Old Élan invoice", Status: "done", ClosedTS: 500})

	search := func(past bool, query string, beforeTS, beforeID int64, limit int) []int64 {
		t.Helper()
		rows, err := s.SearchInboxFollowups(ctx, GlobalProfile, past, false, query, beforeTS, beforeID, 0, 0, limit)
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]int64, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		return ids
	}
	for _, c := range []struct {
		query string
		past  bool
		want  []int64
	}{
		{"élan", false, []int64{content, progress, title}},
		{"élan", true, []int64{closed}},
		{"zoë", false, []int64{progress}},
		{"überweisung", false, []int64{content}},
		{"brûlée", false, []int64{summary}},
		{"ñandú", false, []int64{}},
		{"renewal", false, []int64{title}},
		{"", false, []int64{summary, content, progress, title}},
	} {
		if got := search(c.past, c.query, 0, 0, 10); !slices.Equal(got, c.want) {
			t.Fatalf("search %q past=%v = %v, want %v", c.query, c.past, got, c.want)
		}
	}
	// The limit and the page cursor count matching rows only.
	if got := search(false, "élan", 0, 0, 2); !slices.Equal(got, []int64{content, progress}) {
		t.Fatalf("first page = %v", got)
	}
	if got := search(false, "élan", 200, progress, 2); !slices.Equal(got, []int64{title}) {
		t.Fatalf("second page = %v", got)
	}
	if got := search(false, "élan", 0, 0, 0); len(got) != 0 {
		t.Fatalf("empty page = %v", got)
	}
}
