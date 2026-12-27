package store

import "testing"

func TestRetiredMessageExpiryPreservesPendingContentAndReplayFence(t *testing.T) {
	ctx := t.Context()
	s := openTestAt(t, 73)
	const account = "imessage:expiry-fixture"
	const room = "imessage/expiry-fixture"
	conversation := deviceSyncChat(t, s, account, "imessage", room, "Alice")
	for _, stmt := range []string{
		`INSERT INTO most_message_expiry_policy VALUES (?, ?, 3600000, 1)`,
		`INSERT INTO most_expired_message VALUES (?, ?, '$removed')`,
	} {
		if _, err := s.DB.ExecContext(ctx, stmt, account, room); err != nil {
			t.Fatal(err)
		}
	}
	deviceSyncMessage(t, s, account, conversation, "$pending", "orchard", 10, "", "")
	var due int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM most_message_expiry`).Scan(&due); err != nil || due != 1 {
		t.Fatalf("legacy deadline missing: %d, %v", due, err)
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE most_message_expiry SET expires_ms=1`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.Upgrade(ctx); err != nil {
			t.Fatal(err)
		}
	}
	deviceSyncMessage(t, s, account, conversation, "$new", "lantern", 20, "", "")
	deviceSyncMessage(t, s, account, conversation, "$accepted", "maple", 21, "", "")
	if _, err := s.DB.ExecContext(ctx, `UPDATE most_item SET send_status='pending' WHERE native_id='$accepted'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE most_item SET send_status='sent' WHERE native_id='$accepted'`); err != nil {
		t.Fatal(err)
	}
	var deadlines, policies, rows int
	err := s.DB.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM most_message_expiry WHERE expires_ms=1),
		(SELECT COUNT(*) FROM most_message_expiry_policy),
		(SELECT COUNT(*) FROM most_item WHERE conversation_id=?)`, conversation).Scan(&due, &policies, &rows)
	if err != nil || due != 1 || policies != 1 || rows != 3 {
		t.Fatalf("legacy data changed: old deadlines=%d policies=%d items=%d err=%v", due, policies, rows, err)
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM most_message_expiry`).Scan(&deadlines); err != nil || deadlines != 1 {
		t.Fatalf("retired timer created a deadline: %d, %v", deadlines, err)
	}
	for _, item := range []*Item{
		{AccountID: account, ConversationID: conversation, Kind: "message", NativeID: "$removed"},
		{AccountID: account, ConversationID: conversation, Kind: "message", NativeID: "$late-edit", RelationType: "edit", RelatesTo: "$removed"},
	} {
		if inserted, err := s.InsertHistoricalItem(ctx, item); err != nil || inserted {
			t.Fatalf("expired replay was accepted: %t, %v", inserted, err)
		}
	}
	assertSearchIndexHits(t, s, "orchard", 1)
}
