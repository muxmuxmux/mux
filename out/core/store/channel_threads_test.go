package store

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
)

func TestChannelThreadsIndexesHistoricalRelationsAndPagesWithinExactChat(t *testing.T) {
	ctx := context.Background()
	s := openTestAt(t, 75)
	if err := s.UpsertAccount(ctx, &Account{ID: "slack:test", Kind: "chat", Network: "slack"}); err != nil {
		t.Fatal(err)
	}
	convID, _, err := s.EnsureConversation(ctx, "!fixture-channel", "slack:test", "group")
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := s.EnsureConversation(ctx, "!other-channel", "slack:test", "group")
	if err != nil {
		t.Fatal(err)
	}
	insert := func(id string, convID int64, ts int64, payload string) *Item {
		t.Helper()
		it := &Item{AccountID: "slack:test", ConversationID: convID, NativeID: id,
			Kind: "message", EventType: "m.room.message", TS: ts, Payload: json.RawMessage(payload)}
		if inserted, err := s.InsertItem(ctx, it, false); err != nil || !inserted {
			t.Fatalf("insert %s: %v, %v", id, inserted, err)
		}
		return it
	}
	const thread = `{"m.relates_to":{"rel_type":"m.thread","event_id":"$parent","is_falling_back":true,"m.in_reply_to":{"event_id":"$parent"}}}`
	parent := insert("$parent", convID, 1, `{"body":"Fixture"}`)
	older := insert("$older", convID, 10, thread)
	newer := insert("$newer", convID, 10, thread)
	insert("$quote", convID, 11, `{"m.relates_to":{"m.in_reply_to":{"event_id":"$parent"}}}`)
	insert("$different-thread", convID, 12, `{"m.relates_to":{"rel_type":"m.thread","event_id":"$other-root"}}`)
	otherParent := insert("$other-root", other, 2, `{"body":"Other"}`)
	wrongChat := insert("$wrong-chat", other, 13, thread)
	if _, err := s.DB.ExecContext(ctx, "UPDATE most_item SET payload = 'malformed json' WHERE id = ?", wrongChat.ID); err != nil {
		t.Fatal(err)
	}
	insert("$also-wrong-chat", other, 14, thread)

	if err := s.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	conv, err := s.GetConversation(ctx, convID)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.ChannelThreadPage(ctx, conv, "$parent", 0, 0, 1)
	if err != nil || len(rows) != 1 || rows[0].ID != newer.ID || rows[0].ChannelThreadRoot != "$parent" {
		t.Fatalf("newest reply = %+v, %v", rows, err)
	}
	rows, err = s.ChannelThreadPage(ctx, conv, "$parent", newer.TS, newer.ID, 10)
	if err != nil || len(rows) != 1 || rows[0].ID != older.ID || rows[0].Reply == nil || !rows[0].Reply.Found {
		t.Fatalf("previous reply = %+v, %v", rows, err)
	}
	counts, err := s.ChannelThreadCounts(ctx, conv, []int64{parent.ID, otherParent.ID})
	if err != nil || len(counts) != 1 || counts["$parent"] != 2 {
		t.Fatalf("counts = %v, %v", counts, err)
	}
	timeline, err := s.ListItems(ctx, convID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if ids := len(timeline); ids != 5 || !slices.ContainsFunc(timeline, func(it *Item) bool { return it.NativeID == "$quote" && it.ChannelThreadRoot == "" }) {
		t.Fatalf("native replies or ordinary quotes disappeared from the channel: %+v", timeline)
	}
}
