package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

// BenchmarkMessageReactions reads the reactions of one message, and of a screen of messages, in a
// long chat of an account with many other chats.
func BenchmarkMessageReactions(b *testing.B) {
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
	if err = s.UpsertAccount(ctx, &Account{ID: "slack:1", Kind: "chat", Network: "slack"}); err != nil {
		b.Fatal(err)
	}
	alice, _, err := s.EnsureIdentity(ctx, "slack", "alice", "")
	if err != nil {
		b.Fatal(err)
	}
	if err = s.SetIdentityName(ctx, alice, "Alice"); err != nil {
		b.Fatal(err)
	}
	const chats, messages, screen = 20, 2000, 40
	var chat int64
	var shown []int64
	for i := range chats {
		native := fmt.Sprintf("!c%d:most.local", i)
		conv, _, err := s.EnsureConversation(ctx, native, "slack:1", "group")
		if err != nil {
			b.Fatal(err)
		}
		chat = conv
		shown = shown[:0]
		for j := range messages {
			it := &Item{AccountID: "slack:1", ConversationID: conv, Kind: "message", NativeID: fmt.Sprintf("%s/%d", native, j),
				TS: int64(1_700_000_000_000 + j*10), Summary: "hello", FromMe: true, Payload: []byte("{}")}
			if _, err = s.InsertItem(ctx, it, false); err != nil {
				b.Fatal(err)
			}
			if j < messages-screen {
				continue
			}
			shown = append(shown, it.ID)
			if _, err = s.InsertItem(ctx, &Item{AccountID: "slack:1", ConversationID: conv, Kind: "message",
				NativeID: it.NativeID + "/reaction", TS: it.TS + 1, Summary: "👍", RelatesTo: it.NativeID, RelationType: "reaction",
				SenderIdentityID: &alice, Payload: []byte("{}")}, false); err != nil {
				b.Fatal(err)
			}
		}
	}
	conv, err := s.GetConversation(ctx, chat)
	if err != nil || conv == nil {
		b.Fatal(conv, err)
	}
	for _, c := range []struct {
		name string
		ids  []int64
	}{{"one message", shown[:1]}, {"a screen of messages", shown}} {
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				if got, err := s.MessageReactions(ctx, conv, c.ids); err != nil || len(got) != 1 || got[0].Count != len(c.ids) {
					b.Fatal(got, err)
				}
			}
		})
	}
}
