package api

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"most/core/store"
)

// TestReceiptPolicyMatrix: the effective mode of a chat from the global mode, its network's mode and
// its own override, and what marking read does in each mode (chat-networks.md "Incognito").
func TestReceiptPolicyMatrix(t *testing.T) {
	globals := map[string]ReceiptPolicy{
		"normal": {},
		"never":  {Incognito: true},
		"manual": {Incognito: true, Chosen: ModeManual},
	}
	for name, p := range globals {
		if got := string(p.Global()); got != name {
			t.Errorf("global %s = %s", name, got)
		}
		// The chat's own override wins over everything.
		if p.ModeFor("whatsapp", OverrideAlways) != ModeNormal || p.ModeFor("whatsapp", OverrideNever) != ModeNever {
			t.Errorf("%s: chat override not applied", name)
		}
		// A network's mode wins over the global one; other networks follow the global mode.
		p.Networks = map[string]ReceiptMode{"telegram": ModeManual}
		if p.ModeFor("telegram", "") != ModeManual || p.ModeFor("whatsapp", "") != p.Global() {
			t.Errorf("%s: network override wrong", name)
		}
	}
	cases := []struct {
		mode       ReceiptMode
		auto       bool
		mark, send bool
	}{
		{ModeNormal, true, true, true},
		{ModeNormal, false, true, true},
		{ModeNever, true, true, false},
		{ModeNever, false, true, false},
		{ModeManual, true, false, false},
		{ModeManual, false, true, true},
	}
	for _, tc := range cases {
		if d := DecideRead(tc.mode, tc.auto); d.MarkLocal != tc.mark || d.SendReceipt != tc.send {
			t.Errorf("%s auto=%v: %+v", tc.mode, tc.auto, d)
		}
	}
	typing := ReceiptPolicy{}
	if !typing.TypingAllowed(ModeNormal) || !typing.TypingAllowed(ModeManual) || typing.TypingAllowed(ModeNever) {
		t.Error("typing follows the mode wrongly")
	}
	typing.TypingOff = true
	if typing.TypingAllowed(ModeNormal) {
		t.Error("typing switch off ignored")
	}
}

// TestNothingSentAutomatically: opening a chat in Incognito or Manual mode sends no receipt, Manual
// leaves it unread, and only an explicit action sends one; the settings persist.
func TestNothingSentAutomatically(t *testing.T) {
	ctx := context.Background()
	c, _ := newBareCore(t)
	var sent []int64
	c.receiptHook = func(id int64) { sent = append(sent, id) }
	c.explicitReceipt = func(*store.Conversation, string) error { return nil }
	st := c.Store
	_ = st.UpsertAccount(ctx, &store.Account{ID: "whatsapp:1", Kind: "chat", Network: "whatsapp"})
	conv, _, err := st.EnsureConversation(ctx, "!dm:most.local", "whatsapp:1", "dm")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.InsertItem(ctx, &store.Item{AccountID: "whatsapp:1", ConversationID: conv, Kind: "message", NativeID: "$in", TS: 1000, Summary: "hi"}, true); err != nil {
		t.Fatal(err)
	}
	unread := func() int {
		cv, _ := st.GetConversation(ctx, conv)
		return cv.UnreadCount
	}
	set := func(body string) {
		t.Helper()
		if _, ok, err := c.handleReceipts("settings.set_privacy", []byte(body)); !ok || err != nil {
			t.Fatalf("set_privacy %s: %v %v", body, ok, err)
		}
	}
	reset := func() { _ = st.SetConversationUnread(ctx, conv, true); sent = nil }

	// Normal: opening marks read and sends.
	reset()
	if err = c.markRead(conv, true); err != nil || unread() != 0 || len(sent) != 1 {
		t.Fatalf("normal open: unread %d, sent %v, %v", unread(), sent, err)
	}
	// Incognito: opening marks read here only; Mark as read sends nothing either.
	set(`{"receipt_mode":"never"}`)
	reset()
	_ = c.markRead(conv, true)
	_ = c.markRead(conv, false)
	if unread() != 0 || len(sent) != 0 {
		t.Fatalf("never: unread %d, sent %v", unread(), sent)
	}
	if f, _ := c.features(conv); f.SendTyping || f.ReceiptMode != "never" {
		t.Fatalf("never features: %+v", f)
	}
	// Manual: opening leaves it unread and sends nothing; Mark as read does both.
	set(`{"receipt_mode":"manual"}`)
	reset()
	_ = c.markRead(conv, true)
	if unread() == 0 || len(sent) != 0 {
		t.Fatalf("manual open: unread %d, sent %v", unread(), sent)
	}
	_ = c.markRead(conv, false)
	if unread() != 0 || len(sent) != 1 {
		t.Fatalf("manual mark read: unread %d, sent %v", unread(), sent)
	}
	// The banner's explicit Send read receipt works in any mode.
	set(`{"receipt_mode":"never"}`)
	reset()
	if err = c.sendReceiptNow(conv); err != nil || len(sent) != 1 {
		t.Fatalf("explicit receipt: %v %v", sent, err)
	}
	// "Always send receipts here" makes this chat Normal while Incognito is on.
	if _, _, err = c.handleReceipts("chat.set_receipts", []byte(`{"conversation_id":`+strconv.FormatInt(conv, 10)+`,"value":"always"}`)); err != nil {
		t.Fatal(err)
	}
	reset()
	_ = c.markRead(conv, true)
	if len(sent) != 1 {
		t.Fatalf("always override: sent %v", sent)
	}
	// The quick toggle off is Normal; on returns to the chosen mode.
	if _, _, err = c.handleReceipts("chat.set_receipts", []byte(`{"conversation_id":`+strconv.FormatInt(conv, 10)+`,"value":""}`)); err != nil {
		t.Fatal(err)
	}
	set(`{"receipt_mode":"manual"}`)
	if _, _, err = c.handleMessages("settings.set_incognito", []byte(`{"on":false}`)); err != nil {
		t.Fatal(err)
	}
	if c.receiptPolicy().Global() != ModeNormal {
		t.Fatal("toggle off is not Normal")
	}
	_, _, _ = c.handleMessages("settings.set_incognito", []byte(`{"on":true}`))
	if c.receiptPolicy().Global() != ModeManual {
		t.Fatal("toggle on did not return to Manual")
	}
	view := c.settingsView()
	if view["receipt_mode"] != "manual" || view["incognito"] != true {
		t.Fatalf("settings view %v", view)
	}
}

// TestExplicitReceiptPassesIncognito: in Incognito, and in a chat set to "Never send receipts here",
// opening and Mark as read send nothing, while the banner's Send read receipt goes out once for the
// newest message someone else sent, and its failure reaches the caller.
func TestExplicitReceiptPassesIncognito(t *testing.T) {
	ctx := context.Background()
	c, _ := newBareCore(t)
	var queued []int64
	c.receiptHook = func(id int64) { queued = append(queued, id) }
	var explicit []string
	var fail error
	c.explicitReceipt = func(conv *store.Conversation, eventID string) error {
		explicit = append(explicit, eventID)
		return fail
	}
	st := c.Store
	_ = st.UpsertAccount(ctx, &store.Account{ID: "telegram:1", Kind: "chat", Network: "telegram"})
	conv, _, err := st.EnsureConversation(ctx, "!tg:most.local", "telegram:1", "dm")
	if err != nil {
		t.Fatal(err)
	}
	// No message from them yet: there is nothing to send a receipt for, and the tap says so.
	if err = c.sendReceiptNow(conv); err == nil || len(explicit) != 0 {
		t.Fatalf("empty chat: %v, sent %v", err, explicit)
	}
	for _, it := range []*store.Item{
		{AccountID: "telegram:1", ConversationID: conv, Kind: "message", NativeID: "$old", TS: 1000, Summary: "hi"},
		{AccountID: "telegram:1", ConversationID: conv, Kind: "message", NativeID: "$newest", TS: 2000, Summary: "there?"},
		{AccountID: "telegram:1", ConversationID: conv, Kind: "message", NativeID: "$mine", TS: 3000, Summary: "yes", FromMe: true},
	} {
		if _, err = st.InsertItem(ctx, it, !it.FromMe); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err = c.handleReceipts("settings.set_privacy", []byte(`{"receipt_mode":"never"}`)); err != nil {
		t.Fatal(err)
	}
	for _, override := range []string{"", OverrideNever} {
		if _, _, err = c.handleReceipts("chat.set_receipts", []byte(`{"conversation_id":`+strconv.FormatInt(conv, 10)+`,"value":"`+override+`"}`)); err != nil {
			t.Fatal(err)
		}
		queued, explicit, fail = nil, nil, nil
		_ = st.SetConversationUnread(ctx, conv, true)
		_ = c.markRead(conv, true)
		_ = c.markRead(conv, false)
		if len(queued) != 0 || len(explicit) != 0 {
			t.Fatalf("override %q: Incognito sent %v %v", override, queued, explicit)
		}
		_ = st.SetConversationUnread(ctx, conv, true)
		if err = c.sendReceiptNow(conv); err != nil {
			t.Fatalf("override %q: explicit receipt: %v", override, err)
		}
		if len(explicit) != 1 || explicit[0] != "$newest" {
			t.Fatalf("override %q: explicit receipt for %v, want [$newest]", override, explicit)
		}
		if cv, _ := st.GetConversation(ctx, conv); cv.UnreadCount != 0 {
			t.Fatalf("override %q: still %d unread after the receipt", override, cv.UnreadCount)
		}
		// The mode is unchanged: the tap was a one-time override.
		if m := c.chatMode(&store.Conversation{ID: conv, Network: "telegram"}); m != ModeNever {
			t.Fatalf("override %q: mode %s after the tap", override, m)
		}
	}
	fail = errors.New("the account is not connected")
	if _, _, err = c.handleReceipts("channel.send_receipt", []byte(`{"conversation_id":`+strconv.FormatInt(conv, 10)+`}`)); err == nil || err.Error() != fail.Error() {
		t.Fatalf("failure not reported: %v", err)
	}
}

// TestLinkPreviewFetching: off by default; when on, only in Normal-mode chats (chat-networks.md
// "Link previews").
func TestLinkPreviewFetching(t *testing.T) {
	ctx := context.Background()
	c, _ := newBareCore(t)
	_ = c.Store.UpsertAccount(ctx, &store.Account{ID: "telegram:1", Kind: "chat", Network: "telegram"})
	conv, _, _ := c.Store.EnsureConversation(ctx, "!t:most.local", "telegram:1", "dm")
	may := func() bool {
		f, _ := c.features(conv)
		return f.FetchLinkPreviews
	}
	if may() {
		t.Fatal("fetching is on by default")
	}
	if _, _, err := c.handleReceipts("settings.set_privacy", []byte(`{"link_previews":true}`)); err != nil {
		t.Fatal(err)
	}
	if !may() {
		t.Fatal("fetching not allowed in a Normal chat")
	}
	if _, _, err := c.handleReceipts("settings.set_privacy", []byte(`{"receipt_mode":"manual"}`)); err != nil {
		t.Fatal(err)
	}
	if may() {
		t.Fatal("fetching allowed in a Manual chat")
	}
}

// TestMarkUnreadFrom: the unread count is the messages from others from the chosen one on, the start
// is kept, Manual's opening keeps it, and marking read clears both (views.md "Message actions").
func TestMarkUnreadFrom(t *testing.T) {
	ctx := context.Background()
	c, _ := newBareCore(t)
	st := c.Store
	_ = st.UpsertAccount(ctx, &store.Account{ID: "messenger:1", Kind: "chat", Network: "messenger"})
	conv, _, _ := st.EnsureConversation(ctx, "!m:most.local", "messenger:1", "dm")
	for _, it := range []*store.Item{
		{NativeID: "$a", TS: 1000}, {NativeID: "$b", TS: 2000}, {NativeID: "$mine", TS: 2500, FromMe: true}, {NativeID: "$c", TS: 3000},
	} {
		it.AccountID, it.ConversationID, it.Kind, it.Summary = "messenger:1", conv, "message", "x"
		if _, err := st.InsertItem(ctx, it, false); err != nil {
			t.Fatal(err)
		}
	}
	res, ok, err := c.handleChatActions("channel.mark_unread_from", []byte(`{"conversation_id":`+strconv.FormatInt(conv, 10)+`,"native_id":"$b"}`))
	if !ok || err != nil {
		t.Fatalf("mark_unread_from: %v %v", ok, err)
	}
	if got := res.(map[string]any)["unread_count"]; got != 2 {
		t.Fatalf("unread count %v, want 2 ($b and $c)", got)
	}
	if f, _ := c.features(conv); f.UnreadFrom != "$b" {
		t.Fatalf("unread start %q", f.UnreadFrom)
	}
	_, _, _ = c.handleReceipts("settings.set_privacy", []byte(`{"receipt_mode":"manual"}`))
	_ = c.markRead(conv, true)
	if f, _ := c.features(conv); f.UnreadFrom != "$b" {
		t.Fatal("Manual's opening cleared the unread start")
	}
	_ = c.markRead(conv, false)
	cv, _ := st.GetConversation(ctx, conv)
	if f, _ := c.features(conv); f.UnreadFrom != "" || cv.UnreadCount != 0 {
		t.Fatalf("Mark as read left %q, %d unread", f.UnreadFrom, cv.UnreadCount)
	}
}
