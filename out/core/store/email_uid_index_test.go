package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// TestEmailUIDIndexUpgradeFromV78: v79 adds one index to a v78 store without changing a row, also
// with content that is not JSON or holds a UID of another type, repeating it changes nothing, and the
// search for the messages of a mailbox reads only the index.
func TestEmailUIDIndexUpgradeFromV78(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "most.db")+"?_foreign_keys=on&_txlock=immediate&_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := New(db)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.upgradeTo(ctx, 78))
	must(s.UpsertAccount(ctx, &Account{ID: "gmail:1", Kind: "email", Network: "gmail"}))
	must(s.UpsertAccount(ctx, &Account{ID: "gmail:2", Kind: "email", Network: "gmail"}))
	conv, _, err := s.EnsureConversation(ctx, "<thread@example.com>", "gmail:1", "email_thread")
	must(err)
	for _, r := range [][4]string{
		{"gmail:1", "email", "one", `{"uid":11,"uid_validity":7}`},
		{"gmail:1", "email", "two", `{"uid":12,"uid_validity":7}`},
		{"gmail:1", "email", "older mailbox", `{"uid":13,"uid_validity":6}`},
		{"gmail:1", "email", "no uid", `{"uid_validity":7}`},
		{"gmail:1", "email", "zero", `{"uid":0,"uid_validity":7}`},
		{"gmail:1", "email", "malformed", `{"uid":14,"uid_validity":7`},
		{"gmail:1", "email", "empty", ``},
		{"gmail:1", "email", "list", `[7]`},
		{"gmail:1", "message", "chat", `{"uid":15,"uid_validity":7}`},
		{"gmail:2", "email", "other account", `{"uid":16,"uid_validity":7}`},
	} {
		_, err = db.ExecContext(ctx, `INSERT INTO most_item(account_id, conversation_id, kind, native_id, ts, summary, payload)
			VALUES (?, ?, ?, ?, 100, 'Hello Bob', ?)`, r[0], conv, r[1], r[2], r[3])
		must(err)
	}
	state := func() (indexes int, rows string) {
		t.Helper()
		must(db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'most_item_email_uid_idx'),
			(SELECT group_concat(id || account_id || kind || native_id || payload, '|') FROM (SELECT * FROM most_item ORDER BY id))`).Scan(&indexes, &rows))
		return indexes, rows
	}
	indexes, before := state()
	if indexes != 0 {
		t.Fatal("a v78 store already has the index")
	}
	for range 2 {
		must(s.upgradeTo(ctx, 79))
		_, err = db.ExecContext(ctx, upgrades[78])
		must(err)
		if indexes, after := state(); indexes != 1 || after != before {
			t.Fatalf("after v79: %d indexes, rows changed %t", indexes, after != before)
		}
	}
	var version int
	must(db.QueryRowContext(ctx, `SELECT version FROM most_version`).Scan(&version))
	if version != 79 {
		t.Fatalf("version %d; want 79", version)
	}
	// Later writes of content that is not JSON are accepted too.
	_, err = db.ExecContext(ctx, `UPDATE most_item SET payload = 'not json' WHERE native_id = 'older mailbox'`)
	must(err)

	query := `SELECT id, conversation_id, CAST(` + EmailUIDSQL + ` AS INTEGER) FROM most_item
		WHERE account_id = ? AND kind = 'email' AND ` + EmailUIDValiditySQL + ` = ? AND ` + EmailUIDSQL + ` > 0`
	var uids string
	must(db.QueryRowContext(ctx, `SELECT group_concat(uid, ',') FROM (SELECT `+strings.Replace(strings.TrimPrefix(query, "SELECT "), "AS INTEGER)", "AS INTEGER) AS uid", 1)+` ORDER BY uid)`,
		"gmail:1", 7).Scan(&uids))
	if uids != "11,12" {
		t.Fatalf("messages of the mailbox = %s; want 11,12", uids)
	}
	var id, parent, unused int
	var plan, integrity string
	must(db.QueryRowContext(ctx, "EXPLAIN QUERY PLAN "+query, "gmail:1", 7).Scan(&id, &parent, &unused, &plan))
	if !strings.Contains(plan, "COVERING INDEX most_item_email_uid_idx") {
		t.Fatalf("plan = %s", plan)
	}
	must(db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity))
	if integrity != "ok" {
		t.Fatal(integrity)
	}
}
