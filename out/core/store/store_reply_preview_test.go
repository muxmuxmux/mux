package store

import (
	"context"
	"testing"
)

// A reply shows the quoted message as it now stands (data-model.md): its newest edit that went
// through, and nothing once it was deleted. A failed edit or delete of it changes nothing.
func TestReplyPreviewFollowsEditsAndRemovalsOfTheQuotedMessage(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	_ = s.UpsertAccount(ctx, &Account{ID: "wa:1", Kind: "chat", Network: "whatsapp"})
	dm, _, err := s.EnsureConversation(ctx, "!dm:most.local", "wa:1", "dm")
	if err != nil {
		t.Fatal(err)
	}
	insert := func(it *Item) {
		t.Helper()
		it.AccountID, it.ConversationID, it.Kind = "wa:1", dm, "message"
		if _, err := s.InsertItem(ctx, it, false); err != nil {
			t.Fatal(err)
		}
	}
	reply := func(native, target string, ts int64) *Item {
		return &Item{NativeID: native, TS: ts, Summary: "re", FromMe: true, SendStatus: "sent",
			Payload: []byte(`{"msgtype":"m.text","body":"re","m.relates_to":{"m.in_reply_to":{"event_id":"` + target + `"}}}`)}
	}
	insert(&Item{NativeID: "$edited", TS: 1000, Summary: "lunch?"})
	insert(&Item{NativeID: "$e1", TS: 1100, Summary: "lunch at 1?", RelatesTo: "$edited", RelationType: "edit"})
	insert(&Item{NativeID: "$e2", TS: 1200, Summary: "lunch at 2?", RelatesTo: "$edited", RelationType: "edit"})
	insert(&Item{NativeID: "$e3", TS: 1300, Summary: "never sent", FromMe: true, RelatesTo: "$edited", RelationType: "edit", SendStatus: "failed"})
	insert(&Item{NativeID: "$kept", TS: 2000, Summary: "mine", FromMe: true, SendStatus: "sent"})
	insert(&Item{NativeID: "$kept-del", TS: 2100, FromMe: true, RelatesTo: "$kept", RelationType: "redaction", SendStatus: "failed"})
	insert(&Item{NativeID: "$deleted", TS: 3000, Summary: "oops"})
	insert(&Item{NativeID: "$deleted-del", TS: 3100, RelatesTo: "$deleted", RelationType: "redaction"})
	insert(reply("$r1", "$edited", 4000))
	insert(reply("$r2", "$kept", 4100))
	insert(reply("$r3", "$deleted", 4200))

	items, err := s.ListItems(ctx, dm, 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*ReplyPreview{}
	for _, it := range items {
		if it.Reply != nil {
			got[it.NativeID] = it.Reply
		}
	}
	if r := got["$r1"]; r == nil || !r.Found || r.Redacted || r.Summary != "lunch at 2?" {
		t.Errorf("reply to an edited message = %+v", r)
	}
	if r := got["$r2"]; r == nil || !r.Found || r.Redacted || r.Summary != "mine" || !r.FromMe {
		t.Errorf("reply to a message whose delete failed = %+v", r)
	}
	if r := got["$r3"]; r == nil || !r.Found || !r.Redacted || r.Summary != "" {
		t.Errorf("reply to a deleted message = %+v", r)
	}
}
