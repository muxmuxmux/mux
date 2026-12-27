package api

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"most/core/store"
)

func TestHubChatPagesKeepFilterAndPassMissingAnchor(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	const account = "telegram:page-fixture"
	now := time.Date(2026, time.June, 20, 13, 0, 0, 0, time.UTC).UnixMilli()
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	for i := range 7 {
		native := fmt.Sprintf("fixture-page-%d", i)
		id, _, err := c.Store.EnsureConversation(ctx, native, account, "dm")
		if err != nil {
			t.Fatal(err)
		}
		item := &store.Item{ConversationID: id, AccountID: account, Kind: "message",
			NativeID: native + "/message", TS: now, Summary: "Paging fixture"}
		if _, err := c.Store.InsertItem(ctx, item, false); err != nil {
			t.Fatal(err)
		}
	}
	params := map[string]any{"profile_id": store.GlobalProfile, "account_ids": []string{account}, "limit": 2}
	page := func(cursor string) hubThreadsPage {
		t.Helper()
		params["cursor"] = cursor
		var got hubThreadsPage
		if err := json.Unmarshal(call(t, c, "hub.threads_page", params), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := page("")
	if len(first.Threads) != 2 || first.NextCursor == "" {
		t.Fatalf("first page = %+v", first)
	}
	mismatch, err := json.Marshal(map[string]any{
		"profile_id": store.EverythingProfile, "account_ids": []string{account}, "limit": 2, "cursor": first.NextCursor,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.hubThreadsPage(ctx, mismatch); err == nil {
		t.Fatal("cursor accepted in a different profile")
	}
	anchor := first.Threads[1]
	if _, err := c.Store.DB.ExecContext(ctx,
		"UPDATE most_conversation SET last_activity_ts=0 WHERE id=?", anchor.ConversationID); err != nil {
		t.Fatal(err)
	}
	seen := []int64{first.Threads[0].ConversationID, anchor.ConversationID}
	for cursor := first.NextCursor; cursor != ""; {
		next := page(cursor)
		if len(next.Threads) == 0 || len(next.Threads) > 2 || next.NextCursor == cursor {
			t.Fatalf("pagination made no progress: %+v", next)
		}
		for _, row := range next.Threads {
			seen = append(seen, row.ConversationID)
		}
		cursor = next.NextCursor
	}
	if len(seen) != 7 || !slices.IsSortedFunc(seen, func(a, b int64) int {
		if a > b {
			return -1
		}
		if a < b {
			return 1
		}
		return 0
	}) || len(slices.Compact(slices.Clone(seen))) != 7 {
		t.Fatalf("equal-time boundary skipped or repeated a chat: %v", seen)
	}
}
