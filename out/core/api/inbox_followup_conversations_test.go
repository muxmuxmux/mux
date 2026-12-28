package api

import (
	"slices"
	"testing"

	"most/core/store"
)

func TestLinkedInboxFollowupsRespectSourceAccessAndDismissal(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	account := "telegram:linked-matter-fixture"
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	conversation := func(id string) int64 {
		t.Helper()
		chat, _, err := c.Store.EnsureConversation(ctx, id, account, "dm")
		if err != nil {
			t.Fatal(err)
		}
		return chat
	}
	first, second := conversation("first"), conversation("second")
	call := func(method string, p map[string]any) any {
		t.Helper()
		result, err := callInboxFollowupFixture(t, c, method, p)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	projected := func(ids ...int64) {
		t.Helper()
		list := call("followups.linked", nil).([]linkedInboxFollowup)
		if len(ids) == 0 {
			if len(list) != 0 {
				t.Fatalf("unexpected Matter projection: %+v", list)
			}
		} else if len(list) != 1 || !slices.Equal(list[0].ConversationIDs, ids) {
			t.Fatalf("want conversations %v, got %+v", ids, list)
		}
	}
	call("followups.create", map[string]any{"title": "Standalone matter"})
	matter := call("followups.create", map[string]any{
		"title": "Linked matter", "conversation_id": first, "next_action": "Send the drawing",
	}).(inboxFollowupView)
	for _, chat := range []int64{first, second} {
		matter = call("followups.attach", map[string]any{
			"id": matter.ID, "expected_revision": matter.Revision, "link": map[string]any{"kind": "chat", "id": chat},
		}).(inboxFollowupView)
	}
	projected(first, second)
	list := call("followups.linked", nil).([]linkedInboxFollowup)
	if list[0].ID != matter.ID || list[0].Revision != matter.Revision || list[0].NextAction != "Send the drawing" {
		t.Fatalf("wrong Matter card: %+v", list[0])
	}

	hidden, err := c.Store.GetConversation(ctx, second)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SetShowInIncognito(ctx, hidden, true); err != nil {
		t.Fatal(err)
	}
	projected(first)

	waiting := call("followups.command", map[string]any{
		"id": matter.ID, "revision": matter.Revision, "text": "waiting",
	}).(inboxFollowupCommand).Followup
	dismissed := call("followups.dismiss", map[string]any{
		"id": waiting.ID, "revision": waiting.Revision,
	}).(inboxFollowupView)
	projected()
	restored := call("followups.command", map[string]any{
		"id": dismissed.ID, "revision": dismissed.Revision, "text": "undo",
	}).(inboxFollowupCommand).Followup
	if restored.Status != "waiting" {
		t.Fatalf("undo lost the previous status: %s", restored.Status)
	}
	projected(first)
	if err := c.Store.DeleteConversation(ctx, first); err != nil {
		t.Fatal(err)
	}
	projected()
}
