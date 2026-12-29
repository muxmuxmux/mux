package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

// BenchmarkInsertLiveReaction stores a reaction to one of the user's messages from a person who
// has sent many messages.
func BenchmarkInsertLiveReaction(b *testing.B) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(b.TempDir(), "most.db")+
		"?_foreign_keys=on&_txlock=immediate&_busy_timeout=5000&_journal_mode=WAL&_synchronous=OFF")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { db.Close() })
	s := New(db)
	if err = s.Upgrade(ctx); err != nil {
		b.Fatal(err)
	}
	if err = s.UpsertAccount(ctx, &Account{ID: "whatsapp:1", Kind: "chat", Network: "whatsapp"}); err != nil {
		b.Fatal(err)
	}
	alice, _, err := s.EnsureIdentity(ctx, "whatsapp", "alice", "")
	if err != nil {
		b.Fatal(err)
	}
	chat, _, err := s.EnsureConversation(ctx, "!dm:most.local", "whatsapp:1", "dm")
	if err != nil {
		b.Fatal(err)
	}
	const received = 30000
	for i := range received {
		if _, err = s.InsertItem(ctx, &Item{AccountID: "whatsapp:1", ConversationID: chat, Kind: "message", NativeID: fmt.Sprintf("$in%d", i),
			TS: int64(1_700_000_000_000 + i*1000), Summary: "hello", SenderIdentityID: &alice, Payload: []byte(`{"msgtype":"m.text"}`)}, false); err != nil {
			b.Fatal(err)
		}
	}
	n := 0
	for b.Loop() {
		b.StopTimer()
		n++
		ts := int64(1_800_000_000_000 + n*1000)
		own := fmt.Sprintf("$own%d", n)
		if _, err = s.InsertItem(ctx, &Item{AccountID: "whatsapp:1", ConversationID: chat, Kind: "message", NativeID: own, TS: ts,
			Summary: "lunch?", FromMe: true, SendStatus: "sent", Payload: []byte(`{"msgtype":"m.text"}`)}, false); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		inserted, line, err := s.InsertLiveReaction(ctx, &Item{AccountID: "whatsapp:1", ConversationID: chat, Kind: "message",
			NativeID: own + "/reaction", TS: ts + 1, Summary: "👍", RelatesTo: own, RelationType: "reaction", SenderIdentityID: &alice,
			Payload: []byte(`{}`)})
		if err != nil || !inserted || line == "" {
			b.Fatal(inserted, line, err)
		}
	}
}
