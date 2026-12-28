package store

import (
	"context"
	"strings"
	"testing"
)

func TestMessageSearchIndexTracksEditsAndTranscripts(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	conv := searchIndexConversation(t, s)
	base := &Item{AccountID: "telegram:fixture", ConversationID: conv, NativeID: "$original",
		Kind: "message", EventType: "m.room.message", Summary: "orchard", TS: 1}
	insertSearchItem(t, s, base)
	assertSearchIndexHits(t, s, "orchard", 1)
	edit := &Item{AccountID: base.AccountID, ConversationID: conv, NativeID: "$edit", Kind: "message",
		EventType: "m.room.message", RelationType: "edit", RelatesTo: base.NativeID, Summary: "harbor", TS: 2, SendStatus: "pending"}
	insertSearchItem(t, s, edit)
	assertSearchIndexHits(t, s, "harbor", 0)
	if _, err := s.DB.Exec(`UPDATE most_item SET send_status = 'sent' WHERE id = ?`, edit.ID); err != nil {
		t.Fatal(err)
	}
	assertSearchIndexHits(t, s, "harbor", 1)
	assertSearchIndexHits(t, s, "orchard", 0)
	insertSearchItem(t, s, &Item{AccountID: base.AccountID, ConversationID: conv, NativeID: "$edit-redaction",
		EventType: "m.room.redaction", RelationType: "redaction", RelatesTo: edit.NativeID, Kind: "message", TS: 3})
	assertSearchIndexHits(t, s, "harbor", 0)
	assertSearchIndexHits(t, s, "orchard", 1)
	if _, err := s.PutItemText(ctx, &ItemText{ItemID: base.ID, Kind: "transcript", Text: "compass"}); err != nil {
		t.Fatal(err)
	}
	assertSearchIndexHits(t, s, "compass", 1)
	insertSearchItem(t, s, &Item{AccountID: base.AccountID, ConversationID: conv, NativeID: "$original-redaction",
		EventType: "m.room.redaction", RelationType: "redaction", RelatesTo: base.NativeID, Kind: "message", TS: 4})
	assertSearchIndexHits(t, s, "orchard", 0)
	assertSearchIndexHits(t, s, "compass", 0)
	var rows int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM most_fts WHERE ref = ? AND kind IN ('item', 'transcript')`, base.ID).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("redacted item has %d postings: %v", rows, err)
	}
}

func TestMessageSearchIndexRepairsLegacyPostings(t *testing.T) {
	ctx := context.Background()
	s := openTestAt(t, 67)
	conv := searchIndexConversation(t, s)
	old := &Item{AccountID: "telegram:fixture", ConversationID: conv, NativeID: "$old",
		Kind: "message", EventType: "m.room.message", Summary: "basalt", TS: 1}
	insertSearchItem(t, s, old)
	missing := &Item{AccountID: old.AccountID, ConversationID: conv, NativeID: "$missing",
		Kind: "message", EventType: "m.room.message", Summary: "lantern", TS: 1}
	insertSearchItem(t, s, missing)
	for _, q := range []string{
		`DELETE FROM most_fts WHERE text = 'lantern'`,
		`INSERT INTO most_fts(rowid, text, kind, ref) VALUES (999998, 'orphaned', 'item', 499999)`,
	} {
		if _, err := s.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.DB.Exec(`WITH RECURSIVE seq(n) AS (VALUES (1) UNION ALL SELECT n+1 FROM seq WHERE n < 130)
		INSERT INTO most_item (account_id, conversation_id, native_id, kind, ts, summary)
		SELECT 'telegram:fixture', ?, '$filler-' || n, 'message', n, 'filler' FROM seq`, conv); err != nil {
		t.Fatal(err)
	}
	if err := s.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	status, err := s.RepairSearchIndexBatch(ctx)
	if err != nil || !status.Remaining || status.Scanned != 128 {
		t.Fatalf("first batch: %+v %v", status, err)
	}
	resumed := New(s.DB)
	if err := resumed.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	status, err = resumed.SearchIndexStatus(ctx)
	if err != nil || status.Scanned != 128 {
		t.Fatalf("resume cursor: %+v %v", status, err)
	}
	for i := 0; i < 8 && status.Remaining; i++ {
		status, err = resumed.RepairSearchIndexBatch(ctx)
		if err != nil {
			t.Fatal(err)
		}
	}
	if status.Remaining || status.State != "ready" {
		t.Fatalf("repair unfinished: %+v", status)
	}
	assertSearchIndexHits(t, resumed, "lantern", 1)
	assertSearchIndexHits(t, resumed, "basalt", 1)
	var source, orphan int
	if err = s.DB.QueryRow(`SELECT COUNT(*) FROM most_item`).Scan(&source); err != nil || source != 132 {
		t.Fatalf("source item count = %d, %v", source, err)
	}
	if err = s.DB.QueryRow(`SELECT COUNT(*) FROM most_fts WHERE rowid = 999998`).Scan(&orphan); err != nil || orphan != 0 {
		t.Fatalf("orphan postings = %d, %v", orphan, err)
	}
	status, err = resumed.ScheduleSearchIndexRepair(ctx)
	if err != nil || !status.Remaining || status.Scanned != 0 {
		t.Fatalf("manual repair: %+v %v", status, err)
	}
}

func TestMessageSearchIndexRepairUsesPageLookups(t *testing.T) {
	ctx := context.Background()
	s := openTestAt(t, 67)
	conv := searchIndexConversation(t, s)
	if _, err := s.DB.Exec(`WITH RECURSIVE page(n) AS (VALUES (1) UNION ALL SELECT n+1 FROM page WHERE n < 4096)
		INSERT INTO most_item (account_id, conversation_id, native_id, kind, event_type, ts, summary)
		SELECT 'telegram:fixture', ?, '$search-plan-' || n, 'message', 'm.room.message', n, 'fictional message' FROM page`, conv); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`INSERT INTO most_item_text (item_native_id, kind, text, updated_ts)
		SELECT native_id, 'transcript', 'fictional transcript', ts FROM most_item`); err != nil {
		t.Fatal(err)
	}
	if err := s.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`ANALYZE`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, query string }{
		{"prune items", pruneSearchItems},
		{"fill items", fillSearchItems},
		{"prune postings", pruneSearchPostings},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := s.DB.QueryContext(ctx, "EXPLAIN QUERY PLAN "+tc.query, `[2,4,6]`)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var plan strings.Builder
			for rows.Next() {
				var id, parent, unused int
				var detail string
				if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
					t.Fatal(err)
				}
				plan.WriteString(detail + "\n")
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			p := plan.String()
			if !strings.Contains(p, "SEARCH it USING INTEGER PRIMARY KEY") ||
				!strings.Contains(p, "(item_native_id=? AND kind=?)") ||
				strings.Contains(p, "SCAN it\n") || strings.Contains(p, "SCAN it ") {
				t.Fatalf("repair must look up source rows and transcripts directly for the selected page:\n%s", p)
			}
		})
	}
}

func TestSearchScopedLimitsAfterApplyingConversationScope(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	selected := searchIndexConversation(t, s)
	other, _, err := s.EnsureConversation(ctx, "!other:most.local", "telegram:fixture", "dm")
	if err != nil {
		t.Fatal(err)
	}
	wanted := &Item{AccountID: "telegram:fixture", ConversationID: selected, NativeID: "$selected",
		Kind: "message", EventType: "m.room.message", Summary: "a barometer in this room", TS: 1}
	insertSearchItem(t, s, wanted)
	insertSearchItem(t, s, &Item{AccountID: wanted.AccountID, ConversationID: other, NativeID: "$other",
		Kind: "message", EventType: "m.room.message", Summary: "barometer barometer barometer", TS: 2})
	hits, err := s.SearchScoped(ctx, "barometer", 1, map[int64]bool{selected: true, other: false})
	if err != nil || len(hits) != 1 || hits[0].Ref != wanted.ID {
		t.Fatalf("scoped search did not return the selected conversation at limit 1: %+v %v", hits, err)
	}
}

func searchIndexConversation(t testing.TB, s *Store) int64 {
	t.Helper()
	ctx := context.Background()
	if err := s.UpsertAccount(ctx, &Account{ID: "telegram:fixture", Kind: "chat", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	conv, _, err := s.EnsureConversation(ctx, "!fixture:most.local", "telegram:fixture", "dm")
	if err != nil {
		t.Fatal(err)
	}
	return conv
}

func insertSearchItem(t *testing.T, s *Store, item *Item) {
	t.Helper()
	if added, err := s.InsertItem(context.Background(), item, false); err != nil || !added {
		t.Fatalf("insert item: %t %v", added, err)
	}
}

func assertSearchIndexHits(t *testing.T, s *Store, term string, count int) {
	t.Helper()
	hits, err := s.SearchItems(context.Background(), ItemSearch{Query: term, Best: 5, Newest: 5})
	if err != nil || len(hits) != count {
		t.Fatalf("matches for %q = %d, %v; want %d", term, len(hits), err, count)
	}
}
