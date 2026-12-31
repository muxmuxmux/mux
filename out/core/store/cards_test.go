package store

import (
	"context"
	"testing"
)

// TestRefreshCardSummaries: a Meta card stored as "Photo" gets its card text, and nothing else moves.
func TestRefreshCardSummaries(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	_ = s.UpsertAccount(ctx, &Account{ID: "messenger:1", Kind: "chat", Network: "messenger"})
	conv, _, _ := s.EnsureConversation(ctx, "!m:most.local", "messenger:1", "group")
	for _, it := range []*Item{
		{NativeID: "$card", Summary: "Photo", EventType: "m.room.message",
			Payload: []byte(`{"msgtype":"m.image","body":"x","com.beeper.meta.full_post_title":"Bob offered you CA$250"}`)},
		{NativeID: "$plain", Summary: "hi", EventType: "m.room.message", Payload: []byte(`{"msgtype":"m.text","body":"hi"}`)},
	} {
		it.AccountID, it.ConversationID, it.Kind, it.TS = "messenger:1", conv, "message", 1000
		if _, err := s.InsertItem(ctx, it, false); err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.RefreshCardSummaries(ctx, "", func(string, []byte) (string, bool) { return "Bob offered you CA$250", true })
	if err != nil || n != 1 {
		t.Fatalf("refreshed %d, %v", n, err)
	}
	if it, _ := s.ItemByNativeID(ctx, "$card"); it.Summary != "Bob offered you CA$250" {
		t.Fatalf("card summary = %q", it.Summary)
	}
	if hits, _ := s.Search(ctx, "offered", 5); len(hits) == 0 {
		t.Fatal("refreshed card is not searchable")
	}
	if it, _ := s.ItemByNativeID(ctx, "$plain"); it.Summary != "hi" {
		t.Fatalf("plain message changed to %q", it.Summary)
	}
}

func TestRefreshCardSummariesPreservesConcurrentChanges(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if _, err := s.DB.Exec(`PRAGMA journal_mode = WAL`); err != nil {
		t.Fatal(err)
	}
	const account = "messenger:1"
	if err := s.UpsertAccount(ctx, &Account{ID: account, Kind: "chat", Network: "messenger"}); err != nil {
		t.Fatal(err)
	}
	conv, _, err := s.EnsureConversation(ctx, "!example:most.local", account, "group")
	if err != nil {
		t.Fatal(err)
	}
	const nativeID = "$legacy"
	if _, err = s.InsertItem(ctx, &Item{AccountID: account, ConversationID: conv, Kind: "message",
		NativeID: nativeID, TS: 1000, EventType: "m.room.message", Summary: "Saved message",
		Payload: []byte(`{"com.beeper.meta.full_post_title":"An old listing"}`)}, true); err != nil {
		t.Fatal(err)
	}
	n, err := s.RefreshCardSummaries(ctx, "", func(string, []byte) (string, bool) {
		if _, err := s.DB.ExecContext(ctx, `UPDATE most_item SET payload = '{}', summary = 'Live update' WHERE native_id = ?`, nativeID); err != nil {
			t.Error(err)
			return "", false
		}
		return "An old listing", true
	})
	if err != nil || n != 0 {
		t.Fatalf("refreshed %d rows, %v", n, err)
	}
	got, err := s.ItemByNativeID(ctx, nativeID)
	if err != nil || got == nil || got.Summary != "Live update" {
		t.Fatalf("stored message after refresh: %+v, %v", got, err)
	}
}
