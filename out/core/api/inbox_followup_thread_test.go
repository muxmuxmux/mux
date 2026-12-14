package api

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"most/core/store"
)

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
