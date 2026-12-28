package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestIncomingReplyCommitsWithExactBatchAndExpires(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "incoming-reply.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	s := New(db)
	if err := s.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	const account, route = "fixture-account", "fixture-room"
	if err := s.UpsertAccount(ctx, &Account{ID: account, Kind: "chat", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	convID, _, err := s.EnsureConversation(ctx, route, account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)
	item := &Item{AccountID: account, ConversationID: convID, NativeID: "fixture-incoming", Kind: "message",
		Summary: "Which entrance is open?", TS: now.UnixMilli()}
	if _, err := s.InsertItem(ctx, item, false); err != nil {
		t.Fatal(err)
	}
	ref := AnalyzerRef{ItemID: item.ID, ConversationID: convID, Fingerprint: "fixture-revision"}
	if err = s.QueueAnalyzerRef(ctx, GlobalProfile, 0, ref, now.UnixMilli(), false); err != nil {
		t.Fatal(err)
	}
	now = now.Add(35 * time.Second)
	batch, err := s.ReserveIncomingBatch(ctx, GlobalProfile, now, false)
	if err != nil || batch.ID == 0 {
		t.Fatalf("reserve: %v, %v", batch.ID, err)
	}
	if ok, err := s.ChargeIncomingSourceCall(ctx, batch, now, batch.Refs, func(context.Context, *sql.Tx) error { return nil }); err != nil || !ok {
		t.Fatalf("charge: %v, %v", ok, err)
	}
	position, err := s.IncomingReplyPosition(ctx, convID, item.ID)
	if err != nil || position != item.ID {
		t.Fatalf("position: %v, %v", position, err)
	}
	reply := IncomingReplySuggestion{Ref: ref, Chat: AnalyzerChat{ID: convID, Account: account, Native: route},
		Position: position, Generation: batch.Generation, Text: "I’m checking which entrance is open."}
	blocked := errors.New("source access changed")
	if err := s.FinishIncomingBatch(ctx, batch, now.UnixMilli(), batch.Refs, func(*Store) error { return blocked }, reply); !errors.Is(err, blocked) {
		t.Fatalf("failed recheck: %v", err)
	}
	if got, _, err := s.IncomingReply(ctx, GlobalProfile, convID, now.UnixMilli()); err != nil || got != nil {
		t.Fatalf("uncommitted reply became visible: %v, %v", got, err)
	}
	if err := s.FinishIncomingBatch(ctx, batch, now.UnixMilli(), batch.Refs, func(*Store) error { return nil }, reply); err != nil {
		t.Fatal(err)
	}
	if got, expires, err := s.IncomingReply(ctx, GlobalProfile, convID, now.UnixMilli()); err != nil || got == nil || *got != reply ||
		expires != now.Add(IncomingReplyTTL).UnixMilli() {
		t.Fatalf("committed reply or expiry: %v, %v, %v", got, expires, err)
	}
	if got, _, err := s.IncomingReply(ctx, "fixture-other-profile", convID, now.UnixMilli()); err != nil || got != nil {
		t.Fatalf("reply crossed profiles: %v, %v", got, err)
	}
	if got, _, err := s.IncomingReply(ctx, GlobalProfile, convID, now.Add(IncomingReplyTTL).UnixMilli()); err != nil || got != nil {
		t.Fatalf("expired reply: %v, %v", got, err)
	}
	newer := &Item{AccountID: account, ConversationID: convID, NativeID: "fixture-replied", Kind: "message", FromMe: true,
		Summary: "Use the side entrance.", TS: item.TS}
	if _, err := s.InsertItem(ctx, newer, false); err != nil {
		t.Fatal(err)
	}
	if got, err := s.IncomingReplyPosition(ctx, convID, item.ID); err != nil || got != 0 {
		t.Fatalf("reply at the same time failed to invalidate the old source: %v, %v", got, err)
	}
}
