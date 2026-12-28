package store

import "testing"

func TestMuxChatReceiptAndPendingSurviveReplay(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	const account = "muxchat:peer"
	const chat = "muxchat:peer/dm"
	conv := deviceSyncChat(t, s, account, "muxchat", chat, "Synthetic device")
	incoming := &Item{AccountID: account, ConversationID: conv, NativeID: "muxchat:peer/in/id", Kind: "message",
		EventType: "m.room.message", TS: 1, Summary: "furniture"}
	added, err := s.InsertMuxChatIncoming(ctx, incoming, "id", "digest")
	if err != nil || !added {
		t.Fatalf("wanted first accepted receipt, got %v, %v", added, err)
	}
	if err := s.DeleteItem(ctx, incoming.ID); err != nil {
		t.Fatal(err)
	}
	reopened := New(s.DB)
	if known, err := reopened.MuxChatReceived(ctx, account, "id", "digest"); err != nil || !known {
		t.Fatalf("receipt was lost after item removal: %v %v", known, err)
	}
	if added, err := reopened.InsertMuxChatIncoming(ctx, incoming, "id", "digest"); err != nil || added {
		t.Fatalf("repeat resurrected a local removal: %v, %v", added, err)
	}
	if _, err := reopened.InsertMuxChatIncoming(ctx, incoming, "id", "changed"); err == nil {
		t.Fatal("a different message reused a previously accepted delivery ID")
	}

	outgoing := &Item{AccountID: account, ConversationID: conv, NativeID: "muxchat:peer/out/id",
		Kind: "message", EventType: "m.room.message", TS: 2, FromMe: true, Summary: "fixture", SendStatus: "pending"}
	if added, err := s.InsertItem(ctx, outgoing, false); err != nil || !added {
		t.Fatalf("insert queued item: %v, %v", added, err)
	}
	pending, err := reopened.NextMuxChatSend(ctx, account, chat)
	if err != nil || pending == nil || pending.NativeID != outgoing.NativeID {
		t.Fatalf("pending delivery was lost on reopen: %v, %v", pending, err)
	}
	if pending, err = reopened.NextMuxChatSend(ctx, "muxchat:other", chat); err != nil || pending != nil {
		t.Fatalf("outbox was not isolated to its recipient: %v, %v", pending, err)
	}
	if count, err := reopened.CountMuxChatPending(ctx, account, chat); err != nil || count != 1 {
		t.Fatalf("expected one durable pending message: %d, %v", count, err)
	}
	if count, err := reopened.CountMuxChatPending(ctx, "muxchat:other", chat); err != nil || count != 0 {
		t.Fatalf("pending count crossed recipients: %d, %v", count, err)
	}
	if _, err := s.SetItemSendStatus(ctx, outgoing.NativeID, "delivered", ""); err != nil {
		t.Fatal(err)
	}
	if pending, err = reopened.NextMuxChatSend(ctx, account, chat); err != nil || pending != nil {
		t.Fatalf("acknowledged item remained pending: %v, %v", pending, err)
	}
	if count, err := reopened.CountMuxChatPending(ctx, account, chat); err != nil || count != 0 {
		t.Fatalf("acknowledged item remained in pending count: %d, %v", count, err)
	}
}
