package store

import (
	"context"
	"testing"
)

func TestSearchPersonIDsKeepsNameAmongMessageMatches(t *testing.T) {
	s, person := personSearchFlood(t, 2200)
	ids, err := s.SearchPersonIDs(context.Background(), "jord", 1)
	if err != nil || len(ids) != 1 || ids[0] != person {
		t.Fatalf("name search in a message-heavy index returned %v: %v", ids, err)
	}
}

func BenchmarkPersonSearchCandidatesWithMessageFlood(b *testing.B) {
	s, person := personSearchFlood(b, 12000)
	ctx := context.Background()
	b.Run("MixedSearch", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			hits, err := s.Search(ctx, "jord", 2000)
			if err != nil || len(hits) != 2000 {
				b.Fatalf("mixed search returned %d hits: %v", len(hits), err)
			}
		}
	})
	b.Run("PersonIDs", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			ids, err := s.SearchPersonIDs(ctx, "jord", 2000)
			if err != nil || len(ids) != 1 || ids[0] != person {
				b.Fatalf("name search returned %v: %v", ids, err)
			}
		}
	})
}

func personSearchFlood(t testing.TB, messages int) (*Store, int64) {
	t.Helper()
	s := openTest(t)
	conv := searchIndexConversation(t, s)
	result, err := s.DB.Exec(`INSERT INTO most_person(display_name) VALUES ('Jordan Avery Morgan')`)
	if err != nil {
		t.Fatal(err)
	}
	person, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(`WITH RECURSIVE numbers(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM numbers WHERE n < ?)
		INSERT INTO most_item (account_id, conversation_id, native_id, kind, ts, summary)
		SELECT 'telegram:fixture', ?, '$person-search-message-' || n, 'message', n, 'Jordan' FROM numbers`, messages, conv); err != nil {
		t.Fatal(err)
	}
	return s, person
}
