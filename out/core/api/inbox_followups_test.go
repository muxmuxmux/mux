package api

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"most/core/store"
)

func callInboxFollowupFixture(t *testing.T, c *Core, method string, params map[string]any) (any, error) {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	return c.handle(method, raw)
}

func TestInboxFollowupLifecycleAndScope(t *testing.T) {
	loc := time.FixedZone("fixture", -5*60*60)
	clock := time.Date(2026, 11, 11, 0, 15, 0, 0, loc)
	c, _ := newBareCoreWith(t, func() time.Time { return clock }, loc)
	ctx := c.ctx
	run := func(method string, p map[string]any) any {
		t.Helper()
		result, err := callInboxFollowupFixture(t, c, method, p)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	first := run("followups.create", map[string]any{"title": "Get a computer"}).(inboxFollowupView)
	second := run("followups.create", map[string]any{"title": "Send a photo"}).(inboxFollowupView)
	pages := run("followups.list", map[string]any{"limit": 1}).([]inboxFollowupView)
	if len(pages) != 1 || pages[0].ID != second.ID {
		t.Fatalf("stable sort: %+v", pages)
	}
	pages = run("followups.list", map[string]any{"limit": 1, "before_ts": second.ActivityTS, "before_id": second.ID}).([]inboxFollowupView)
	if len(pages) != 1 || pages[0].ID != first.ID {
		t.Fatalf("pagination: %+v", pages)
	}
	due := run("followups.command", map[string]any{"id": first.ID, "revision": first.Revision, "text": "due 2026-11-12"}).(inboxFollowupCommand)
	if due.Followup.DueTS != time.Date(2026, 11, 12, 0, 0, 0, 0, loc).UnixMilli() {
		t.Fatalf("due: %+v", due)
	}
	if _, err := callInboxFollowupFixture(t, c, "followups.dismiss", map[string]any{"id": first.ID, "revision": first.Revision}); !errors.Is(err, store.ErrInboxFollowupRevision) {
		t.Fatalf("stale write: %v", err)
	}
	request := run("followups.command", map[string]any{"id": first.ID, "revision": due.Followup.Revision, "text": "remind me"}).(inboxFollowupCommand)
	if request.Clarification == "" || request.Followup.Revision != due.Followup.Revision {
		t.Fatalf("uncommitted clarification: %+v", request)
	}
	done := run("followups.command", map[string]any{"id": first.ID, "revision": due.Followup.Revision, "text": "bought it yesterday"}).(inboxFollowupCommand).Followup
	if done.Progress != "Bought Nov 10, 2026" || done.Status != "done" || done.ClosedTS != clock.UnixMilli() {
		t.Fatalf("completion: %+v", done)
	}
	past := run("followups.list", map[string]any{"bucket": "past", "query": "bought"}).([]inboxFollowupView)
	if len(past) != 1 || past[0].ID != first.ID {
		t.Fatalf("past search: %+v", past)
	}
	undo := run("followups.command", map[string]any{"id": first.ID, "revision": done.Revision, "text": "undo"}).(inboxFollowupCommand).Followup
	if undo.Status != "open" || undo.ClosedTS != 0 || undo.Progress != "" || undo.DueTS != due.Followup.DueTS || undo.Revision != done.Revision+1 || len(undo.History) != 4 {
		t.Fatalf("undo: %+v", undo)
	}
	if err := c.Store.SetPref(ctx, "", "profile.active", store.EverythingProfile); err != nil {
		t.Fatal(err)
	}
	if list := run("followups.list", nil).([]inboxFollowupView); len(list) != 0 {
		t.Fatalf("Everything leaked Global: %+v", list)
	}
	if _, err := callInboxFollowupFixture(t, c, "followups.get", map[string]any{"id": first.ID}); !errors.Is(err, store.ErrInboxFollowupMissing) {
		t.Fatalf("cross profile get: %v", err)
	}
	if _, err := callInboxFollowupFixture(t, c, "followups.create", map[string]any{"title": "stale screen", "profile_id": "global"}); !errors.Is(err, store.ErrInboxFollowupProfile) {
		t.Fatalf("stale profile: %v", err)
	}
}

func TestInboxFollowupExactSourceAndLinkRevocation(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	const account = "telegram:fixture"
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	chat, _, err := c.Store.EnsureConversation(ctx, "alice", account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := c.Store.EnsureConversation(ctx, "bob", account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	item := &store.Item{ConversationID: chat, AccountID: account, Kind: "message", NativeID: "fixture", TS: 100, Summary: "Still available"}
	if _, err := c.Store.InsertItem(ctx, item, false); err != nil {
		t.Fatal(err)
	}
	p := map[string]any{"title": "Computer", "conversation_id": other, "item_id": item.ID}
	if _, err := callInboxFollowupFixture(t, c, "followups.create", p); !errors.Is(err, errInboxFollowupSource) {
		t.Fatalf("cross chat attachment: %v", err)
	}
	p["conversation_id"] = chat
	raw, err := callInboxFollowupFixture(t, c, "followups.create", p)
	if err != nil {
		t.Fatal(err)
	}
	row := raw.(inboxFollowupView)
	if len(row.Evidence) != 1 || row.Evidence[0].Link == "" || row.Evidence[0].ItemID != item.ID {
		t.Fatalf("evidence: %+v", row.Evidence)
	}
	link := map[string]any{"link": row.Evidence[0].Link, "profile_id": "global"}
	destination, err := callInboxFollowupFixture(t, c, "muxai.resolve_link", link)
	if err != nil || destination.(muxAILinkDestination).Item.ID != item.ID {
		t.Fatalf("link: %+v %v", destination, err)
	}
	filter := map[string]any{"account_id": account, "network": "telegram"}
	raw, err = callInboxFollowupFixture(t, c, "followups.list", filter)
	if err != nil || len(raw.([]inboxFollowupView)) != 1 {
		t.Fatalf("filtered list: %+v %v", raw, err)
	}
	cv, err := c.Store.GetConversation(ctx, chat)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SetShowInIncognito(ctx, cv, true); err != nil {
		t.Fatal(err)
	}
	if _, err := callInboxFollowupFixture(t, c, "muxai.resolve_link", link); !errors.Is(err, errMuxAILinkUnavailable) {
		t.Fatalf("revoked link: %v", err)
	}
	raw, err = callInboxFollowupFixture(t, c, "followups.get", map[string]any{"id": row.ID})
	if err != nil || len(raw.(inboxFollowupView).Evidence) != 0 {
		t.Fatalf("revoked evidence: %+v %v", raw, err)
	}
	raw, err = callInboxFollowupFixture(t, c, "followups.list", filter)
	if err != nil || len(raw.([]inboxFollowupView)) != 0 {
		t.Fatalf("revoked scope match: %+v %v", raw, err)
	}
	if err := c.Store.SetShowInIncognito(ctx, cv, false); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Store.DB.ExecContext(ctx, "UPDATE most_item SET native_id = 'replacement' WHERE id = ?", item.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := callInboxFollowupFixture(t, c, "muxai.resolve_link", link); !errors.Is(err, errMuxAILinkUnavailable) {
		t.Fatalf("reused item row retargeted the link: %v", err)
	}
	raw, err = callInboxFollowupFixture(t, c, "followups.get", map[string]any{"id": row.ID})
	if err != nil || len(raw.(inboxFollowupView).Evidence) != 1 || raw.(inboxFollowupView).Evidence[0].Link != "" {
		t.Fatalf("changed source identity was presented: %+v %v", raw, err)
	}
	raw, err = callInboxFollowupFixture(t, c, "followups.command", map[string]any{
		"id": row.ID, "revision": row.Revision, "text": "detach", "conversation_id": chat, "item_id": item.ID,
	})
	if err != nil || len(raw.(inboxFollowupCommand).Followup.Evidence) != 0 {
		t.Fatalf("detach unavailable source: %+v %v", raw, err)
	}

}
