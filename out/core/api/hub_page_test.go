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

func TestHubChatPagesKeepPinStripSeparateFromActivityOrder(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	const account = "telegram:pin-fixture"
	const otherAccount = "telegram:other-fixture"
	now := time.Date(2026, time.June, 20, 13, 0, 0, 0, time.UTC).UnixMilli()
	for _, id := range []string{account, otherAccount} {
		if err := c.Store.UpsertAccount(ctx, &store.Account{ID: id, Kind: "chat", Network: "telegram"}); err != nil {
			t.Fatal(err)
		}
	}
	addMessage := func(conv int64, accountID, native string, offset int64) {
		t.Helper()
		_, err := c.Store.InsertItem(ctx, &store.Item{ConversationID: conv, AccountID: accountID, Kind: "message",
			NativeID: native, TS: now + offset, Summary: "Hub fixture"}, false)
		if err != nil {
			t.Fatal(err)
		}
	}
	addChat := func(accountID, native string, offset int64) int64 {
		t.Helper()
		conv, _, err := c.Store.EnsureConversation(ctx, native, accountID, "dm")
		if err != nil {
			t.Fatal(err)
		}
		addMessage(conv, accountID, native+"/message", offset)
		return conv
	}
	quiet := addChat(account, "quiet-pin", 10)
	older := addChat(account, "earlier", 20)
	newest := addChat(account, "newest", 30)
	muted := addChat(account, "muted-pin", 50)
	excluded := addChat(otherAccount, "outside-filter", 60)
	if err := c.Store.SetConversationMuted(ctx, muted, true); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{quiet, excluded, muted} {
		if err := c.Store.PinThread(ctx, store.ConversationThreadID(id)); err != nil {
			t.Fatal(err)
		}
	}
	page := func(chronological, stripOnly bool, limit int, cursor string) (hubThreadsPage, error) {
		raw, err := json.Marshal(map[string]any{"profile_id": store.GlobalProfile, "account_ids": []string{account},
			"limit": limit, "cursor": cursor, "pins_in_activity_order": chronological, "pins_in_strip_only": stripOnly})
		if err != nil {
			t.Fatal(err)
		}
		return c.hubThreadsPage(ctx, raw)
	}
	assertRows := func(rows []*store.Thread, want ...int64) {
		t.Helper()
		var ids []int64
		for _, row := range rows {
			ids = append(ids, row.ConversationID)
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("rows %v, want %v", ids, want)
		}
	}
	legacy, err := page(false, false, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	assertRows(legacy.Threads, quiet, muted)
	assertRows(legacy.Pins)
	if _, err := page(true, false, 2, legacy.NextCursor); err == nil {
		t.Fatal("cursor accepted under changed pin ordering")
	}
	first, err := page(true, false, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	assertRows(first.Threads, newest, older)
	assertRows(first.Pins, quiet, muted)
	if !first.Pins[0].Pinned || !first.Pins[1].Muted {
		t.Fatal("strip lost actual pin or mute state")
	}
	next, err := page(true, false, 2, first.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	assertRows(next.Threads, quiet, muted)
	assertRows(next.Pins)
	if next.NextCursor != "" {
		t.Fatal("unexpected further page")
	}
	strip, err := page(false, true, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	assertRows(strip.Threads, newest)
	assertRows(strip.Pins, quiet, muted)
	if _, err := page(false, false, 1, strip.NextCursor); err == nil {
		t.Fatal("strip-only cursor accepted in pinned-rows mode")
	}
	stripNext, err := page(false, true, 1, strip.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	assertRows(stripNext.Threads, older)
	assertRows(stripNext.Pins)
	if stripNext.NextCursor != "" {
		t.Fatal("strip pin took a slot in the ordinary pages")
	}
	addMessage(quiet, account, "quiet-pin/next-message", 40)
	updated, err := page(true, false, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	assertRows(updated.Threads, quiet, newest)
	assertRows(updated.Pins, quiet, muted)
}
