package portablebackup

import (
	"database/sql"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var anchoredMaterializations = []string{"contact_details", "photo_choices", "default_channels", "pins", "archived_threads", "drafts"}

func anchorFixture(t *testing.T) (*sql.DB, string) {
	t.Helper()
	ctx := t.Context()
	recovery, stage := t.TempDir(), t.TempDir()
	archive, err := openUnified(filepath.Join(recovery, unifiedDB), false)
	if err != nil {
		t.Fatal(err)
	}
	if err = createUnified(ctx, archive); err != nil {
		archive.Close()
		t.Fatal(err)
	}
	if err = archive.Close(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(stage, "most.db")
	if err = migratePreparedDB(ctx, file, false); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", sqliteURI(file, url.Values{"_foreign_keys": {"on"}, "_journal_mode": {"delete"}}))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db, recovery
}

// A fresh restore keeps a person-scoped preference only when the identity its
// key names was restored, and compares the whole key.
func TestFreshRestoreKeepsPreferencesOfRestoredIdentitiesOnly(t *testing.T) {
	ctx := t.Context()
	db, recovery := anchorFixture(t)
	identities := [][2]string{
		{"telegram", "alice"}, {"telegram", "room/thread/7"}, {"signal", "bob:1"},
		{"matrix", "@carol:example.com"}, {"androidcontacts", "+16135550101"},
	}
	restored := func(anchor string) bool {
		return slices.ContainsFunc(identities, func(i [2]string) bool { return anchor == i[0]+"/"+i[1] })
	}
	keys := []string{
		"person:telegram/alice", "person:telegram/room/thread/7", "person:signal/bob:1",
		"person:matrix/@carol:example.com", "person:androidcontacts/+16135550101",
		"person:telegram/absent", "person:telegram/alice/", "person:telegram/room", "person:telegram/room/thread",
		"person:telegram", "person:", "person:/alice", "person:signal/alice", "telegram/alice",
		"Person:telegram/alice", "xerson:telegram/alice", "conv:telegram/alice", "telegram:alice", "",
	}
	// Each restored key takes a different photo choice: a logo that needs no
	// identity, then a restored, an absent, a malformed and an empty identity.
	photoChoices := [][2]string{{"initials", ""}, {"", "telegram/room/thread/7"}, {"", "telegram/absent"}, {"", "telegramalice"}, {"", ""}}

	archive, err := openUnified(filepath.Join(recovery, unifiedDB), false)
	if err != nil {
		t.Fatal(err)
	}
	for id, identity := range identities {
		if _, err = archive.ExecContext(ctx, `INSERT INTO identities VALUES(?,?,?,'Fixture','',NULL)`, identity[0], id+1, identity[1]); err != nil {
			t.Fatal(err)
		}
	}
	wantKeys, wantPhotos := []string{}, []string{}
	for n, key := range keys {
		kept := strings.HasPrefix(key, "person:") && restored(strings.TrimPrefix(key, "person:"))
		if kept {
			wantKeys = append(wantKeys, key)
		}
		logo, identity := photoChoices[n%len(photoChoices)][0], photoChoices[n%len(photoChoices)][1]
		if kept && (logo != "" || restored(identity)) {
			wantPhotos = append(wantPhotos, key)
		}
		for _, row := range []struct {
			query string
			args  []any
		}{
			{`INSERT INTO contact_details VALUES('local',?,'contact_detail:synthetic','{"kind":"website","value":"https://example.com"}',1)`, []any{key}},
			{`INSERT INTO photo_choices VALUES('local',?,?,'','',?,0,1)`, []any{key, identity, logo}},
			{`INSERT INTO default_channels VALUES('local',?,'','alice@example.com','',1)`, []any{key}},
			{`INSERT INTO pins VALUES('local',?,1,?,1)`, []any{key, n}},
			{`INSERT INTO archived_threads VALUES('local',?,1,1,1)`, []any{key}},
			{`INSERT INTO drafts VALUES('local',?,'draft',1)`, []any{key}},
		} {
			if _, err = archive.ExecContext(ctx, row.query, append([]any{}, row.args...)...); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err = archive.Close(); err != nil {
		t.Fatal(err)
	}
	if len(wantKeys) != len(identities) || len(wantPhotos) != 2 {
		t.Fatalf("fixture keeps %d keys and %d photo choices", len(wantKeys), len(wantPhotos))
	}

	if err = materializeRows(ctx, db, recovery, mainMaterialization); err != nil {
		t.Fatal(err)
	}
	slices.Sort(wantKeys)
	slices.Sort(wantPhotos)
	for _, check := range []struct {
		name, query string
		want        []string
	}{
		{"contact details", `SELECT scope FROM most_pref WHERE key='contact_detail:synthetic'`, wantKeys},
		{"photo choices", `SELECT scope FROM most_pref WHERE key='photo'`, wantPhotos},
		{"default channels", `SELECT scope FROM most_pref WHERE key='default_channel'`, wantKeys},
		{"pins", `SELECT thread_key FROM most_pin`, wantKeys},
		{"archived threads", `SELECT thread_key FROM most_archive`, wantKeys},
		{"drafts", `SELECT thread_key FROM most_draft`, wantKeys},
	} {
		rows, err := db.QueryContext(ctx, check.query)
		if err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for rows.Next() {
			var key string
			if err = rows.Scan(&key); err != nil {
				t.Fatal(err)
			}
			got = append(got, key)
		}
		rows.Close()
		slices.Sort(got)
		if err = rows.Err(); err != nil || !slices.Equal(got, check.want) {
			t.Fatalf("restored %s = %q, want %q (%v)", check.name, got, check.want, err)
		}
	}
}

// The identity named by each key is looked up through the unique identity
// index. Reading every identity for every preference row is quadratic.
func TestFreshRestoreLooksUpPreferenceIdentitiesByIndex(t *testing.T) {
	ctx := t.Context()
	db, recovery := anchorFixture(t)
	if err := attachUnified(ctx, db, "recovery", filepath.Join(recovery, unifiedDB), true); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, statement := range mainMaterialization {
		if !slices.Contains(anchoredMaterializations, statement.name) {
			continue
		}
		rows, err := db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+statement.sql)
		if err != nil {
			t.Fatal(err)
		}
		lookups := 0
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err = rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			words := strings.Fields(detail)
			if !slices.Contains(words, "i") {
				continue
			}
			if words[0] != "SEARCH" || !strings.Contains(detail, "network=? AND native_id=?") {
				t.Fatalf("restore %s reads identities with %q", statement.name, detail)
			}
			lookups++
		}
		rows.Close()
		if err = rows.Err(); err != nil || lookups == 0 {
			t.Fatalf("restore %s plan has %d identity lookups: %v", statement.name, lookups, err)
		}
		checked++
	}
	if checked != len(anchoredMaterializations) {
		t.Fatalf("checked %d of %d statements", checked, len(anchoredMaterializations))
	}
}
