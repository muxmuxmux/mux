package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/localmx"
	"most/core/store"
)

func TestBlastPreviewsExactSavedRoutesAndFreezesSend(t *testing.T) {
	c, _ := newBareCore(t)
	alice := broadcastPerson(t, c, "Alice Adams", "alice-fixture", true)
	bob := broadcastPerson(t, c, "Bob Bailey", "bob-fixture", true)
	whatsAppRoom := func(name string) string {
		return string(localmx.RoomIDFor("whatsapp", networkid.PortalKey{ID: networkid.PortalID(name), Receiver: "1"}))
	}
	for _, personID := range []int64{alice, bob} {
		cvs, _, err := c.Store.PersonConversations(c.ctx, personID)
		if err != nil || len(cvs) != 1 {
			t.Fatalf("fixture channel: %v", err)
		}
		if _, err = c.Store.DB.ExecContext(c.ctx, `UPDATE most_conversation SET native_id = ? WHERE id = ?`, whatsAppRoom(cvs[0].NativeID), cvs[0].ID); err != nil {
			t.Fatal(err)
		}
	}
	group := groupConversation(t, c, whatsAppRoom("friday"), "Book club")
	aliceThread, bobThread, groupThread := store.PersonThreadID(alice), store.PersonThreadID(bob), store.ConversationThreadID(group)
	tids := []map[string]any{{"thread_id": aliceThread}, {"thread_id": bobThread},
		{"thread_id": groupThread, "conversation_id": group}}
	var g blastGroup
	if err := json.Unmarshal(call(t, c, "blast.save", map[string]any{"name": "Friday", "members": tids}), &g); err != nil {
		t.Fatal(err)
	}
	if len(g.Members) != 3 || g.Members[2].PreferredConversationID != group {
		t.Fatalf("saved members: %+v", g)
	}
	preview := func(body string) blastPreview {
		t.Helper()
		var got blastPreview
		if err := json.Unmarshal(call(t, c, "blast.preview", map[string]any{"id": g.ID, "body": body}), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	blank := preview("")
	if blank.CanSend || blank.ReviewID != "" || len(blank.Recipients) != 3 ||
		slices.Contains(blank.AvailableTokens, "recipient_email") || slices.Contains(blank.AvailableTokens, "recipient_name") ||
		!slices.Contains(blank.AvailableTokens, "greeting_name") {
		t.Fatalf("blank preview: %+v", blank)
	}
	invalid := preview("Hello {recipient_email}")
	if invalid.CanSend || invalid.ReviewID != "" || len(invalid.Warnings) == 0 {
		t.Fatalf("unsafe mixed token preview: %+v", invalid)
	}
	check := preview("Hello {greeting_name}")
	if !check.CanSend || check.ReviewID == "" || len(check.Recipients) != 3 {
		t.Fatalf("missing valid review: %+v", check)
	}
	want := []string{"Hello Alice", "Hello Bob", "Hello everyone"}
	for i, r := range check.Recipients {
		if r.Text != want[i] || r.ConversationID == 0 || i == 1 && r.ConversationID == check.Recipients[0].ConversationID {
			t.Fatalf("wrong preview recipient %d: %+v", i, r)
		}
	}
	if err := callErr(c, "blast.send", map[string]any{"id": g.ID, "review_id": "made-up"}); err == "" {
		t.Fatal("accepted an unreviewed send")
	}
	if _, err := c.Store.DB.ExecContext(c.ctx, `UPDATE most_person SET display_name = 'Alice Example' WHERE id = ?`, alice); err != nil {
		t.Fatal(err)
	}
	var sent, repeated store.Broadcast
	params := map[string]any{"id": g.ID, "review_id": check.ReviewID}
	if err := json.Unmarshal(call(t, c, "blast.send", params), &sent); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(call(t, c, "blast.send", params), &repeated); err != nil {
		t.Fatal(err)
	}
	if sent.ID == 0 || repeated.ID != sent.ID || sent.BlastGroupID != g.ID || len(sent.Recipients) != 3 || sent.Sent != 0 {
		t.Fatalf("confirmation is not an idempotent frozen dispatch: %+v %+v", sent, repeated)
	}
	for i, r := range sent.Recipients {
		if r.Text != want[i] || r.ConversationID != check.Recipients[i].ConversationID {
			t.Fatalf("confirmed different text or channel: %+v", r)
		}
	}
	if next := preview("Another update"); !next.CanSend || next.ReviewID == "" {
		t.Fatalf("second review: %+v", next)
	} else {
		call(t, c, "blast.save", map[string]any{"id": g.ID, "name": "Saturday", "members": tids[:2]})
		if err := callErr(c, "blast.send", map[string]any{"id": g.ID, "review_id": next.ReviewID}); err == "" {
			t.Fatal("sent a review from before the audience changed")
		}
	}
}

// seedBlastNoticeSource creates an acknowledged synthetic send before the Core starts its runner.
func seedBlastNoticeSource(t *testing.T, dir string) (*store.Conversation, int64, int64) {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite3-fk-wal", filepath.Join(dir, "most.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	st := store.New(db)
	if err := st.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	convID := groupConversation(t, &Core{Store: st, ctx: ctx}, "!book-club:most.local", "Book club")
	conv, err := st.GetConversation(ctx, convID)
	if err != nil {
		t.Fatal(err)
	}
	groupID, err := st.SaveBlastGroup(ctx, 0, 0, "Friday", nil)
	if err != nil {
		t.Fatal(err)
	}
	dispatchID, err := st.CreateSavedBlast(ctx, "Hello", []*store.BroadcastRecipient{
		{ConversationID: convID, Network: conv.Network, Text: "Hello", FrozenAccountID: conv.AccountID,
			FrozenConversationNativeID: conv.NativeID},
	}, groupID, 1, "review")
	if err != nil {
		t.Fatal(err)
	}
	dispatch, err := st.GetBroadcast(ctx, dispatchID)
	if err != nil {
		t.Fatal(err)
	}
	recipientID := dispatch.Recipients[0].ID
	if started, err := st.MarkRecipientSending(ctx, recipientID); err != nil || !started {
		t.Fatalf("mark sending: %v, %v", started, err)
	}
	clock := time.Now().UnixMilli()
	source := &store.Item{AccountID: conv.AccountID, ConversationID: convID, NativeID: "$blast-hello", Kind: "message",
		FromMe: true, TS: clock, SendStatus: "pending", Summary: "Hello"}
	if _, err := st.InsertItem(store.WithBlastRecipient(ctx, recipientID), source, false); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetItemSendStatus(ctx, source.NativeID, "sent", ""); err != nil {
		t.Fatal(err)
	}
	if err := st.FinishSavedRecipient(ctx, recipientID, nil); err != nil {
		t.Fatal(err)
	}
	return conv, groupID, clock
}

func TestBlastRoutesOneNoticeAndLeavesSourceUnread(t *testing.T) {
	dir := t.TempDir()
	conv, groupID, clock := seedBlastNoticeSource(t, dir)
	c, events := newBareCoreAt(t, dir, nil, nil)
	convID := conv.ID
	in := &store.Item{AccountID: conv.AccountID, ConversationID: convID, NativeID: "$blast-reply", Kind: "message",
		TS: clock + 1, Summary: "Thanks", Payload: json.RawMessage(`{"msgtype":"m.image"}`)}
	if _, err := c.Store.InsertItem(c.ctx, in, true); err != nil {
		t.Fatal(err)
	}
	(*sink)(c).ItemAdded(c.ctx, in, true)
	count := 0
	for _, e := range events() {
		if e["type"] == "item.added" && e["notify"] == true {
			count++
			if e["blast_id"] != float64(groupID) || e["conversation_id"] != float64(convID) {
				t.Fatalf("routed notice: %+v", e)
			}
		}
	}
	if count != 1 {
		t.Fatalf("got %d notifications, want one", count)
	}
	var timeline []blastEntry
	if err := json.Unmarshal(call(t, c, "blast.timeline", map[string]any{"id": groupID, "limit": 10}), &timeline); err != nil {
		t.Fatal(err)
	}
	if len(timeline) != 2 || timeline[0].Broadcast == nil || timeline[1].Item == nil ||
		timeline[1].Conversation == nil || timeline[1].Item.NativeID != in.NativeID || timeline[1].Conversation.ID != convID {
		t.Fatalf("original references: %+v", timeline)
	}
	otherGroup, err := c.Store.SaveBlastGroup(c.ctx, 0, 0, "Elsewhere", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		p    map[string]any
		kind string
	}{
		{"saved send", map[string]any{"id": groupID, "query": "hello"}, "send"},
		{"reply photo", map[string]any{"id": groupID, "types": []string{"photo"}, "networks": []string{conv.Network}}, "incoming"},
		{"different network", map[string]any{"id": groupID, "query": "hello", "networks": []string{"signal"}}, ""},
		{"unrelated Blast", map[string]any{"id": otherGroup, "query": "thanks"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.p["limit"] = 10
			var matches []blastEntry
			if err := json.Unmarshal(call(t, c, "blast.search", tc.p), &matches); err != nil {
				t.Fatal(err)
			}
			if tc.kind == "" && len(matches) == 0 {
				return
			}
			if len(matches) != 1 || matches[0].Kind != tc.kind {
				t.Fatalf("matches = %+v, want %q", matches, tc.kind)
			}
		})
	}
	call(t, c, "blast.read", map[string]any{"id": groupID})
	after, err := c.Store.GetConversation(c.ctx, convID)
	if err != nil || after.UnreadCount != 1 {
		t.Fatalf("opening the Blast read the source: %+v %v", after, err)
	}
	var group blastGroup
	if err := json.Unmarshal(call(t, c, "blast.get", map[string]any{"id": groupID}), &group); err != nil || group.Unseen != 0 {
		t.Fatalf("read Blast: %+v, %v", group, err)
	}
	if len(group.SearchNetworks) != 1 || group.SearchNetworks[0] != conv.Network {
		t.Fatalf("Blast search networks = %v", group.SearchNetworks)
	}
}

// TestBlastRepliesFromOneChatEachCarryTheChat: the timeline and search read a chat once per call,
// and every reply from it still names it.
func TestBlastRepliesFromOneChatEachCarryTheChat(t *testing.T) {
	dir := t.TempDir()
	conv, groupID, clock := seedBlastNoticeSource(t, dir)
	c, _ := newBareCoreAt(t, dir, nil, nil)
	for i, nativeID := range []string{"$blast-reply-one", "$blast-reply-two"} {
		in := &store.Item{AccountID: conv.AccountID, ConversationID: conv.ID, NativeID: nativeID, Kind: "message",
			TS: clock + 1 + int64(i), Summary: "Thanks", Payload: json.RawMessage(`{"msgtype":"m.image"}`)}
		if _, err := c.Store.InsertItem(c.ctx, in, true); err != nil {
			t.Fatal(err)
		}
	}
	var timeline []blastEntry
	if err := json.Unmarshal(call(t, c, "blast.timeline", map[string]any{"id": groupID, "limit": 10}), &timeline); err != nil {
		t.Fatal(err)
	}
	if len(timeline) != 3 || timeline[0].Broadcast == nil {
		t.Fatalf("timeline: %+v", timeline)
	}
	var matches []blastEntry
	search := map[string]any{"id": groupID, "types": []string{"photo"}, "limit": 10}
	if err := json.Unmarshal(call(t, c, "blast.search", search), &matches); err != nil {
		t.Fatal(err)
	}
	if len(matches) != 2 {
		t.Fatalf("matches: %+v", matches)
	}
	for _, e := range append(timeline[1:], matches...) {
		if e.Kind != "incoming" || e.Item == nil || e.Conversation == nil || e.Conversation.ID != conv.ID {
			t.Fatalf("a reply lost its chat: %+v", e)
		}
	}
}
