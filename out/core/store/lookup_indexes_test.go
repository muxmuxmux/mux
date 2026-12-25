package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// v78 adds four indexes to a v77 store without changing a row, repeating it changes nothing, and
// each statement it is for finds its rows through its index.
func TestLookupIndexesUpgradeFromV77(t *testing.T) {
	ctx := context.Background()
	rec := &planRecorder{dsn: "file:" + filepath.Join(t.TempDir(), "most.db") + "?_foreign_keys=on&_txlock=immediate&_busy_timeout=5000"}
	db := sql.OpenDB(rec)
	t.Cleanup(func() { db.Close() })
	s := New(db)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.upgradeTo(ctx, 77))
	for _, a := range []*Account{{ID: "gmail:1", Kind: "email", Network: "gmail"}, {ID: "github:1", Kind: "github", Network: "github"},
		{ID: "whatsapp:1", Kind: "chat", Network: "whatsapp"}} {
		must(s.UpsertAccount(ctx, a))
	}
	mail, _, err := s.EnsureConversation(ctx, "<thread@example.com>", "gmail:1", "email_thread")
	must(err)
	issue, _, err := s.EnsureConversation(ctx, "github:1/issue/1", "github:1", "group")
	must(err)
	chat, _, err := s.EnsureConversation(ctx, "!chat:most.local", "whatsapp:1", "dm")
	must(err)
	for i, it := range []*Item{
		{AccountID: "gmail:1", ConversationID: mail, Kind: "email", NativeID: "gmail:1/msg/<1@example.com>", FromMe: true, SendStatus: "pending",
			Payload: []byte(`{"message_id":"<1@example.com>"}`)},
		{AccountID: "gmail:1", ConversationID: mail, Kind: "email", NativeID: "malformed"},
		{AccountID: "github:1", ConversationID: issue, Kind: "github", NativeID: "github:1/" + GitHubLocalCommentPrefix + "1", FromMe: true, SendStatus: "pending"},
		{AccountID: "whatsapp:1", ConversationID: chat, Kind: "message", NativeID: "$plain", FromMe: true},
		{AccountID: "whatsapp:1", ConversationID: chat, Kind: "message", NativeID: "$delivered", FromMe: true, SendStatus: "delivered"},
		{AccountID: "whatsapp:1", ConversationID: chat, Kind: "message", NativeID: "$failed", FromMe: true, SendStatus: "failed"},
		{AccountID: "whatsapp:1", ConversationID: chat, Kind: "message", NativeID: "$theirs"},
		{AccountID: "whatsapp:1", ConversationID: chat, Kind: "message", NativeID: "$retrying", FromMe: true, SendStatus: "retrying"},
		{AccountID: "whatsapp:1", ConversationID: chat, Kind: "message", NativeID: "$later", FromMe: true, SendStatus: "sent"},
	} {
		it.TS, it.Summary = int64(101+i), "Hello Bob"
		if inserted, err := s.InsertItem(ctx, it, false); err != nil || !inserted {
			t.Fatalf("insert %s: %v, %v", it.NativeID, inserted, err)
		}
	}
	// A payload that is not JSON never stops an upgrade.
	for _, q := range []string{
		`UPDATE most_item SET payload = 'malformed json' WHERE native_id = 'malformed'`,
		`INSERT INTO most_gphotos_photo (photo_key, title, taken_ts, size, media_path, updated_ts) VALUES
			('a', 'a.jpg', 1, 0, 'album/a.jpg', 1), ('b', 'b.jpg', 2, 7, 'album/b.jpg', 1)`,
		`INSERT INTO most_tracking (id, conversation_id, kind, created_ts, updated_ts) SELECT 1, id, 'delivery', 1, 1
			FROM most_conversation WHERE native_id = '!chat:most.local'`,
		`INSERT INTO most_tracking_source (tracking_id, item_native_id, ts) VALUES (1, 'malformed', 102)`,
	} {
		_, err := db.ExecContext(ctx, q)
		must(err)
	}
	names := []string{"most_gphotos_photo_unsized_idx", "most_item_own_unread_idx", "most_item_unsettled_idx", "most_tracking_source_item_idx"}
	state := func() (indexes []string, rows string) {
		t.Helper()
		found, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'index' AND name IN (?, ?, ?, ?) ORDER BY name`,
			names[0], names[1], names[2], names[3])
		must(err)
		defer found.Close()
		for found.Next() {
			var name string
			must(found.Scan(&name))
			indexes = append(indexes, name)
		}
		must(found.Err())
		must(db.QueryRowContext(ctx, `SELECT
			(SELECT group_concat(id || native_id || ts || from_me || send_status || CAST(payload AS TEXT), '|') FROM (SELECT * FROM most_item ORDER BY id)) ||
			(SELECT group_concat(photo_key || size || media_path, '|') FROM (SELECT * FROM most_gphotos_photo ORDER BY id)) ||
			(SELECT group_concat(tracking_id || item_native_id || ts, '|') FROM most_tracking_source)`).Scan(&rows))
		return indexes, rows
	}
	indexes, before := state()
	if len(indexes) != 0 {
		t.Fatalf("a v77 store already has %v", indexes)
	}
	for range 2 {
		must(s.upgradeTo(ctx, 78))
		_, err := db.ExecContext(ctx, upgrades[77])
		must(err)
		if indexes, after := state(); !slices.Equal(indexes, names) || after != before {
			t.Fatalf("after v78: indexes %v, rows changed %t", indexes, after != before)
		}
	}
	var version int
	must(db.QueryRowContext(ctx, `SELECT version FROM most_version`).Scan(&version))
	if version != 78 {
		t.Fatalf("version %d; want 78", version)
	}
	must(s.Upgrade(ctx))

	usesIndex := func(query, index string, args ...any) {
		t.Helper()
		rows, err := db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, args...)
		if err != nil {
			t.Fatalf("%v\n%s", err, query)
		}
		defer rows.Close()
		var plan strings.Builder
		for rows.Next() {
			var id, parent, unused int
			var detail string
			must(rows.Scan(&id, &parent, &unused, &detail))
			plan.WriteString(detail + "\n")
		}
		must(rows.Err())
		if !strings.Contains(plan.String(), index) {
			t.Errorf("%s\nplan without %s:\n%s", query, index, plan.String())
		}
	}
	// ran is the one statement over the item table a store method just issued.
	ran := func() string {
		t.Helper()
		queries := slices.DeleteFunc(rec.take(), func(q string) bool { return !strings.Contains(q, "most_item") })
		if len(queries) != 1 {
			t.Fatalf("%d statements over the item table: %q", len(queries), queries)
		}
		return queries[0]
	}
	rec.take()
	if n, err := s.OutboundInFlight(ctx, 100); err != nil || n != 3 {
		t.Fatalf("in flight = %d, %v; want 3", n, err)
	}
	usesIndex(ran(), "most_item_unsettled_idx", 100)
	rec.take()
	if sends, err := s.RecoverInterruptedEmailSends(ctx, 200); err != nil || len(sends) != 1 || sends[0].NativeID != "gmail:1/msg/<1@example.com>" {
		t.Fatalf("interrupted emails = %+v, %v", sends, err)
	}
	usesIndex(ran(), "most_item_unsettled_idx", 200)
	rec.take()
	must(s.RecoverInterruptedGitHubComments(ctx))
	usesIndex(ran(), "most_item_unsettled_idx", GitHubLocalCommentPrefix)
	rec.take()
	if newest, err := s.MarkOwnMessagesRead(ctx, chat, 108); err != nil || newest != "$delivered" {
		t.Fatalf("newest read = %q, %v", newest, err)
	}
	usesIndex(ran(), "most_item_own_unread_idx", chat, 108)
	var statuses string
	must(db.QueryRowContext(ctx, `SELECT group_concat(send_status, ',') FROM (SELECT send_status FROM most_item ORDER BY id)`).Scan(&statuses))
	if want := "uncertain,,uncertain,read,read,failed,,retrying,sent"; statuses != want {
		t.Fatalf("statuses = %s; want %s", statuses, want)
	}

	// The Google Photos index (gphotos Writer.Apply and PairCut) and Tracking (refreshStored).
	const size = `UPDATE most_gphotos_photo SET size = (SELECT m.size FROM most_gphotos_media m WHERE m.path = media_path)
		WHERE size = 0 AND EXISTS (SELECT 1 FROM most_gphotos_media m WHERE m.path = media_path)`
	usesIndex(size, "most_gphotos_photo_unsized_idx")
	usesIndex(`SELECT id, media_path FROM most_gphotos_photo WHERE size = 0 AND media_path <> ''`, "most_gphotos_photo_unsized_idx")
	usesIndex(`SELECT s.tracking_id, t.kind, s.finding FROM most_tracking_source s
		JOIN most_tracking t ON t.id = s.tracking_id WHERE s.item_native_id = ?`, "most_tracking_source_item_idx", "malformed")
	_, err = db.ExecContext(ctx, `INSERT INTO most_gphotos_media (path, size) VALUES ('album/a.jpg', 5), ('album/b.jpg', 9)`)
	must(err)
	_, err = db.ExecContext(ctx, size)
	must(err)
	var sizes, integrity string
	must(db.QueryRowContext(ctx, `SELECT group_concat(size, ',') FROM (SELECT size FROM most_gphotos_photo ORDER BY id)`).Scan(&sizes))
	must(db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity))
	if sizes != "5,7" || integrity != "ok" {
		t.Fatalf("photo sizes = %s, integrity = %s", sizes, integrity)
	}
}
