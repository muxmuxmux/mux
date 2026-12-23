package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"most/core/store"
)

func TestInboxFollowupCreationProjectsOnlyTheSavedOriginal(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	const account = "telegram:creation-fixture"
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	chat, _, err := c.Store.EnsureConversation(ctx, "original-fixture", account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	later, _, err := c.Store.EnsureConversation(ctx, "later-fixture", account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	item := &store.Item{ConversationID: chat, AccountID: account, Kind: "message", NativeID: "original-item", TS: 100}
	if _, err := c.Store.InsertItem(ctx, item, false); err != nil {
		t.Fatal(err)
	}
	call := func(method string, params map[string]any) any {
		t.Helper()
		result, err := callInboxFollowupFixture(t, c, method, params)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	created := call("followups.create", map[string]any{"title": "Fixture Matter", "summary": "First summary", "content": "First notes",
		"next_action": "First next step", "conversation_id": chat, "item_id": item.ID}).(inboxFollowupView)
	assertOriginal := func(entry inboxFollowupEntryView) {
		t.Helper()
		if entry.Status != "matter_created" || entry.Creation == nil ||
			*entry.Creation != (inboxFollowupCreationView{Content: "First notes", Summary: "First summary", NextAction: "First next step"}) ||
			len(entry.Links) != 1 || entry.Links[0].ID != item.ID || entry.Links[0].ConversationID != chat || entry.Links[0].Link == "" {
			t.Fatalf("wrong creation projection: %+v", entry)
		}
	}
	assertOriginal(created.Timeline[0])
	if latest := call("followups.list", nil).([]inboxFollowupView)[0].LatestEntry; latest == nil ||
		latest.Status != "matter_created" || latest.Creation != nil || len(latest.Links) != 0 {
		t.Fatalf("the list exposed creation detail: %+v", latest)
	}
	updated := call("followups.update", map[string]any{"id": created.ID, "expected_revision": created.Revision,
		"content": "Edited notes"}).(inboxFollowupView)
	attached := call("followups.attach", map[string]any{"id": created.ID, "expected_revision": updated.Revision,
		"link": map[string]any{"kind": "chat", "id": later}}).(inboxFollowupView)
	assertOriginal(attached.Timeline[0])
	page := call("followups.timeline", map[string]any{"id": created.ID, "before_sequence": attached.Timeline[1].Sequence}).(*inboxFollowupTimelinePage)
	if len(page.Entries) != 1 {
		t.Fatalf("expected one original entry: %+v", page.Entries)
	}
	assertOriginal(page.Entries[0])
	link := page.Entries[0].Links[0].Link
	target := call("muxai.resolve_link", map[string]any{"link": link, "profile_id": store.GlobalProfile}).(muxAILinkDestination)
	if target.Item == nil || target.Item.ID != item.ID {
		t.Fatalf("wrong original source: %+v", target)
	}
	if err := c.Store.DeleteConversation(ctx, chat); err != nil {
		t.Fatal(err)
	}
	reopened := call("followups.get", map[string]any{"id": created.ID}).(inboxFollowupView)
	original := reopened.Timeline[0]
	if original.Status != "matter_created" || original.Creation != nil || len(original.Links) != 0 {
		t.Fatalf("revoked source still exposed data: %+v", original)
	}
	if _, err := callInboxFollowupFixture(t, c, "muxai.resolve_link", map[string]any{"link": link, "profile_id": store.GlobalProfile}); !errors.Is(err, errMuxAILinkUnavailable) {
		t.Fatalf("revoked original link opened: %v", err)
	}
}

func TestInboxFollowupTimelineOlderPagesPreserveScopedOriginals(t *testing.T) {
	c, _ := newBareCore(t)
	profile := store.GlobalProfile
	row, err := c.Store.SaveInboxFollowup(c.ctx, profile, store.InboxFollowup{
		InboxFollowupState: store.InboxFollowupState{Title: "Timeline fixture", Status: "open"},
	}, 1, "Created")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 151; i++ {
		entry := store.InboxFollowupEntry{Kind: "user", Text: fmt.Sprintf("Original %d", i),
			Operation: fmt.Sprintf("fixture:%d", i), TS: int64(i + 2), Revision: row.Revision}
		if _, err := c.Store.AppendInboxFollowupTimeline(c.ctx, profile, row.ID, entry); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := callInboxFollowupFixture(t, c, "followups.get", map[string]any{"id": row.ID})
	if err != nil {
		t.Fatal(err)
	}
	detail := raw.(inboxFollowupView)
	if len(detail.Timeline) != 100 || !detail.TimelineHasMore {
		t.Fatalf("initial count %d, has more %v", len(detail.Timeline), detail.TimelineHasMore)
	}
	before := detail.Timeline[0].Sequence
	for i, want := range []struct {
		count int
		more  bool
	}{{40, true}, {12, false}} {
		raw, err := callInboxFollowupFixture(t, c, "followups.timeline", map[string]any{"id": row.ID, "before_sequence": before})
		if err != nil {
			t.Fatal(err)
		}
		page := raw.(*inboxFollowupTimelinePage)
		if len(page.Entries) != want.count || page.HasMore != want.more {
			t.Fatalf("page %d has %d rows, more %v", i, len(page.Entries), page.HasMore)
		}
		for _, entry := range page.Entries {
			if entry.Sequence != before-1 {
				t.Fatalf("page skipped or repeated sequence %d before %d", entry.Sequence, before)
			}
			before = entry.Sequence
		}
		if !want.more && page.Entries[len(page.Entries)-2].Text != "Original 0" {
			t.Fatal("first original message was not retained")
		}
	}
	if _, err := callInboxFollowupFixture(t, c, "followups.timeline", map[string]any{
		"id": row.ID, "before_sequence": before, "profile_id": "other-profile",
	}); !errors.Is(err, store.ErrInboxFollowupProfile) {
		t.Fatalf("cross-profile page error %v", err)
	}
}

func TestInboxFollowupThreadCursorAndTargetedContext(t *testing.T) {
	c, _ := newBareCore(t)
	run := func(method string, p map[string]any) any {
		t.Helper()
		result, err := callInboxFollowupFixture(t, c, method, p)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	f := run("followups.create", map[string]any{"title": "Synthetic", "summary": "Check delivery", "content": "Private long detail", "next_action": "Open thread"}).(inboxFollowupView)
	if len(f.Timeline) != 1 || !f.Unread {
		t.Fatalf("creation timeline: %+v", f)
	}
	seen := f.Timeline[0].Sequence
	record := store.InboxFollowupEntry{Revision: f.Revision, TS: f.ActivityTS + 1, Kind: "tool",
		Operation: "turn:fixture:tool:1", Reason: "Check the exact request", Result: "Private result", Status: "needs_review", ApprovalID: "review-fixture"}
	seq, err := c.Store.AppendInboxFollowupTimeline(c.ctx, store.GlobalProfile, f.ID, record)
	if err != nil || seq <= seen {
		t.Fatalf("append: %d %v", seq, err)
	}
	run("followups.mark_read", map[string]any{"id": f.ID, "through_revision": seen})
	rows := run("followups.list", map[string]any{"unread_only": true}).([]inboxFollowupView)
	if len(rows) != 1 || rows[0].LatestEntry == nil || rows[0].LatestEntry.Sequence != seq ||
		rows[0].LatestEntry.Reason != record.Reason || rows[0].LatestEntry.Result != "" || rows[0].LatestEntry.ApprovalID != "" ||
		rows[0].Content != "" || rows[0].NextAction != "" {
		t.Fatalf("list projection: %+v", rows)
	}
	detail := run("followups.get", map[string]any{"id": f.ID}).(inboxFollowupView)
	if len(detail.Timeline) != 2 || detail.Timeline[1].Result != record.Result || detail.Timeline[1].ApprovalID != record.ApprovalID ||
		detail.ReadThroughRevision != seen || detail.Revision != f.Revision {
		t.Fatalf("target detail: %+v", detail)
	}
	candidates, err := c.followupCandidates(c.ctx, store.GlobalProfile)
	if err != nil || len(candidates) != 1 || candidates[0].Summary != "Check delivery" {
		t.Fatalf("candidates: %+v %v", candidates, err)
	}
	wire, err := json.Marshal(candidates)
	if err != nil || strings.Contains(string(wire), "Private") || strings.Contains(string(wire), "next_action") {
		t.Fatalf("bulk context: %s %v", wire, err)
	}
	run("followups.mark_read", map[string]any{"id": f.ID, "through_revision": seq})
	if rows := run("followups.list", map[string]any{"unread_only": true}).([]inboxFollowupView); len(rows) != 0 {
		t.Fatalf("marked thread remained unread")
	}
	run("followups.update", map[string]any{"id": f.ID, "expected_revision": f.Revision, "status": "done"})
	candidates, err = c.followupCandidates(c.ctx, store.GlobalProfile)
	if err != nil || len(candidates) != 0 {
		t.Fatalf("closed row included: %+v %v", candidates, err)
	}
	if _, err := c.getScopedFollowup(c.ctx, store.GlobalProfile, f.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SetPref(c.ctx, "", "profile.active", store.EverythingProfile); err != nil {
		t.Fatal(err)
	}
	if _, err := c.getScopedFollowup(c.ctx, store.EverythingProfile, f.ID); !errors.Is(err, store.ErrInboxFollowupMissing) {
		t.Fatalf("cross-profile read: %v", err)
	}
}
