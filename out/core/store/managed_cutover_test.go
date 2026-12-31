package store

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestManagedCutoverUsesDeveloperQueuePredicate(t *testing.T) {
	source, err := os.ReadFile("../../scripts/release-handset/MuxReleaseState.java")
	if err != nil {
		t.Fatal(err)
	}
	_, right, ok := strings.Cut(string(source), `UNSETTLED_SENDS = """`)
	if !ok {
		t.Fatal("developer release probe lost its queue predicate")
	}
	prior, _, ok := strings.Cut(right, `""";`)
	if !ok || strings.Join(strings.Fields(prior), " ") != strings.Join(strings.Fields(managedCutoverQueueSQL), " ") {
		t.Fatal("the public and developer release queue predicates differ")
	}
}

func TestManagedCutoverKeepsDurableWorkAndSettledUncertainSeparate(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := s.DB.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.UpsertAccount(ctx, &Account{ID: "muxchat:fixture", Network: "muxchat", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	conv, _, err := s.EnsureConversation(ctx, "fixture", "muxchat:fixture", "dm")
	if err != nil {
		t.Fatal(err)
	}
	assertCount := func(want int) {
		t.Helper()
		version, count, err := s.ManagedCutoverQueue(ctx)
		if err != nil || version != CurrentSchemaVersion() || count != want {
			t.Fatalf("Store version %d, unsettled %d, want %d: %v", version, count, want, err)
		}
	}
	assertCount(0)
	exec(`INSERT INTO most_blast (id, body_template, created_ts, confirmed_ts, status) VALUES (1, 'Hi', 1, 1, 'sending')`)
	exec(`INSERT INTO most_blast_recipient (blast_id, position, conversation_id, item_native_id, text, status, updated_ts)
		VALUES (1, 0, ?, '$fixture', 'Hi', 'accepted', 1)`, conv)
	assertCount(1)
	item := &Item{AccountID: "muxchat:fixture", ConversationID: conv, Kind: "message", NativeID: "$fixture",
		FromMe: true, TS: 1, Summary: "Alice", SendStatus: "uncertain"}
	if _, err := s.InsertItem(ctx, item, false); err != nil {
		t.Fatal(err)
	}
	assertCount(0)
	exec(`UPDATE most_blast_recipient SET status='queued' WHERE blast_id=1`)
	exec(`INSERT INTO most_scheduled_send (conversation_id, text, due_ts, status, created_ts, updated_ts)
		VALUES (?, 'Later', ?, 'pending', 1, 1)`, conv, time.Now().Add(time.Hour).UnixMilli())
	assertCount(1)
	exec(`UPDATE most_scheduled_send SET due_ts=1`)
	exec(`UPDATE most_item SET send_status='pending' WHERE native_id='$fixture'`)
	assertCount(3)
}
