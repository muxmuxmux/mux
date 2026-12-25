package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

// BenchmarkThreadsWithMailLibrary reads one chat's hub row, one email thread's participants and
// the whole hub, beside a large library of email threads that show their sender's picture.
func BenchmarkThreadsWithMailLibrary(b *testing.B) {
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
	for _, a := range []*Account{{ID: "whatsapp:1", Kind: "chat", Network: "whatsapp"}, {ID: "gmail:1", Kind: "email", Network: "gmail"}} {
		if err = s.UpsertAccount(ctx, a); err != nil {
			b.Fatal(err)
		}
	}
	chat, _, err := s.EnsureConversation(ctx, "!chat:most.local", "whatsapp:1", "group")
	if err != nil {
		b.Fatal(err)
	}
	if _, err = s.InsertItem(ctx, &Item{AccountID: "whatsapp:1", ConversationID: chat, Kind: "message", NativeID: "$chat",
		TS: 1_700_000_000_000, Summary: "hello"}, true); err != nil {
		b.Fatal(err)
	}
	const senders, threads = 200, 5000
	identities := make([]int64, senders)
	for i := range identities {
		if identities[i], _, err = s.EnsureIdentity(ctx, "gmail", fmt.Sprintf("sender%d@example.com", i), ""); err != nil {
			b.Fatal(err)
		}
		if err = s.SetIdentityAvatar(ctx, identities[i], fmt.Sprintf("mxc://most.local/sender%d", i)); err != nil {
			b.Fatal(err)
		}
	}
	var mail int64
	for i := range threads {
		native := fmt.Sprintf("<thread%d@example.com>", i)
		conv, _, err := s.EnsureConversation(ctx, native, "gmail:1", "email_thread")
		if err != nil {
			b.Fatal(err)
		}
		mail = conv
		for j := range 2 {
			if _, err = s.InsertItem(ctx, &Item{AccountID: "gmail:1", ConversationID: conv, Kind: "email", NativeID: fmt.Sprintf("%s/%d", native, j),
				TS: int64(1_600_000_000_000 + i*1000 + j), Summary: "Update", SenderIdentityID: &identities[i%senders]}, true); err != nil {
				b.Fatal(err)
			}
		}
	}
	// The library is read, as most of a mailbox is.
	if _, err = s.DB.ExecContext(ctx, `UPDATE most_conversation SET unread_count = 0 WHERE kind = 'email_thread'`); err != nil {
		b.Fatal(err)
	}
	tid := ConversationThreadID(chat)
	b.Run("one chat", func(b *testing.B) {
		for b.Loop() {
			if t, err := s.GetThread(ctx, tid); err != nil || t == nil {
				b.Fatal(t, err)
			}
		}
	})
	b.Run("one email thread", func(b *testing.B) {
		for b.Loop() {
			if members, err := s.ThreadParticipants(ctx, mail, GlobalProfile); err != nil || len(members) != 1 {
				b.Fatal(members, err)
			}
		}
	})
	b.Run("whole list", func(b *testing.B) {
		for b.Loop() {
			if list, err := s.ListThreads(ctx, HubFilter{}); err != nil || len(list) != threads+1 {
				b.Fatal(len(list), err)
			}
		}
	})
}
