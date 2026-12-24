package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// BenchmarkRelationLookups reads a chat page whose messages quote earlier ones, and the recent
// stickers, in a library of many other messages.
func BenchmarkRelationLookups(b *testing.B) {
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
	const chats, messages, page, replies, stickers = 20, 2000, 50, 10, 100
	now := time.Now().UnixMilli()
	var chat int64
	for i := range chats {
		native := fmt.Sprintf("!c%d:most.local", i)
		conv, _, err := s.EnsureConversation(ctx, native, "whatsapp:1", "group")
		if err != nil {
			b.Fatal(err)
		}
		chat = conv
		for j := range messages {
			it := &Item{AccountID: "whatsapp:1", ConversationID: conv, Kind: "message", NativeID: fmt.Sprintf("%s/%d", native, j),
				TS: now - int64((messages-j)*1000), Summary: "hello", Payload: []byte(`{"msgtype":"m.text","body":"hello"}`)}
			if i == chats-1 && j >= messages-replies {
				it.Payload = fmt.Appendf(nil, `{"msgtype":"m.text","body":"re","m.relates_to":{"m.in_reply_to":{"event_id":"%s/%d"}}}`,
					native, j-page)
			} else if i == 0 && j < stickers {
				it.EventType, it.BlobRef = "m.sticker", fmt.Sprintf("sticker%d", j)
			}
			if _, err = s.InsertItem(ctx, it, false); err != nil {
				b.Fatal(err)
			}
		}
	}
	b.Run("chat page with replies", func(b *testing.B) {
		for b.Loop() {
			items, err := s.ListItems(ctx, chat, 0, page)
			if err != nil || len(items) != page || items[page-1].Reply == nil || !items[page-1].Reply.Found {
				b.Fatal(len(items), err)
			}
		}
	})
	b.Run("recent stickers", func(b *testing.B) {
		for b.Loop() {
			if items, err := s.RecentStickerItems(ctx, stickers, now-365*24*3600*1000); err != nil || len(items) != stickers {
				b.Fatal(len(items), err)
			}
		}
	})
}
