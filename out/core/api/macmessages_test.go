package api

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"most/core/people"
	"most/core/sources/devicecalendar"
	"most/core/store"
)

func TestMacMessagesDeviceSyncTransfersOriginalTextOnly(t *testing.T) {
	c, _ := newBareCore(t)
	c.cfg.MacHost = true
	caption := macMessage{Row: 1, GUID: "with-file", Chat: "fixture", Time: 1700000000000,
		Body: "Original caption", Files: []string{"fixture-private-name.png"}, FromMe: true}
	attachment := caption
	attachment.Row, attachment.GUID, attachment.Body = 2, "file-only", ""
	plain := caption
	plain.Row, plain.GUID, plain.Body, plain.Files = 3, "plain", "Attachments: the user typed this", nil
	call(t, c, "imessage.ingest", map[string]any{"rows": []macMessage{caption, attachment, plain}, "through": 3})
	item, err := c.Store.ItemByNativeID(c.ctx, "imessage/message/fixture/with-file")
	if err != nil || item == nil || !strings.Contains(item.Summary, caption.Files[0]) {
		t.Fatalf("local timeline lost attachment label: %+v, %v", item, err)
	}
	batch, err := c.Store.DeviceSyncExport(c.ctx, 0, 64)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, change := range batch.Changes {
		if !change.Removed {
			texts = append(texts, change.Body)
		}
	}
	if !slices.Equal(texts, []string{caption.Body, plain.Body}) {
		t.Fatalf("paired history included unexpected text: %q", texts)
	}
}

func TestMacMessagesCaptionRepairJournalsOnlyExactLegacyRows(t *testing.T) {
	c, _ := newBareCore(t)
	c.cfg.MacHost = true
	caption := macMessage{Row: 1, GUID: "exact", Chat: "fixture", Time: 1700000000000,
		Body: "Original caption", Files: []string{"fixture-private-name.png"}, FromMe: true}
	unverified := caption
	unverified.Row, unverified.GUID = 2, "unverified"
	call(t, c, "imessage.ingest", map[string]any{
		"rows": []macMessage{caption, unverified}, "through": 2,
	})
	for _, row := range []macMessage{caption, unverified} {
		item, err := c.Store.ItemByNativeID(c.ctx, "imessage/message/"+row.Chat+"/"+row.GUID)
		if err != nil || item == nil {
			t.Fatalf("missing native fixture row: %v", err)
		}
		legacy, err := json.Marshal(map[string]string{"msgtype": "m.text", "body": row.renderedBody()})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Store.SetItemPayload(c.ctx, item.ID, legacy); err != nil {
			t.Fatal(err)
		}
	}
	before, err := c.Store.DeviceSyncExport(c.ctx, 0, 64)
	if err != nil || len(before.Changes) != 2 || !before.Changes[0].Removed || !before.Changes[1].Removed {
		t.Fatalf("untyped legacy history should carry no text: %+v, %v", before, err)
	}
	unverified.Time++
	page, err := json.Marshal(map[string]any{
		"after": 0, "through": 2, "until": 2, "rows": []macMessage{caption, unverified},
	})
	if err != nil {
		t.Fatal(err)
	}
	plan := macMessageCaptionPlan{Until: 2}
	if after, err := c.repairMacMessageCaptions(plan, page); err != nil || after != plan.Until {
		t.Fatalf("repair page did not complete: %d, %v", after, err)
	}
	var stored macMessageCaptionPlan
	ok, err := c.Store.SourceStateJSON(c.ctx, macMessagesAccount, macMessageCaptionState, &stored)
	if err != nil || !ok || stored.After != stored.Until || stored.Until != 2 {
		t.Fatalf("bad repair checkpoint: %+v, %v", stored, err)
	}
	if _, err := c.repairMacMessageCaptions(stored, page); err == nil {
		t.Fatal("accepted a stale caption page")
	}
	// A receipt write could fail after the exact update. Replaying that same
	// page must not write another journal row or hide the old local labels.
	if _, err := c.repairMacMessageCaptions(plan, page); err != nil {
		t.Fatal(err)
	}
	repaired, err := c.Store.DeviceSyncExport(c.ctx, before.Cursor, 64)
	if err != nil || len(repaired.Changes) != 1 || repaired.Changes[0].Body != caption.Body ||
		repaired.Changes[0].Item != before.Changes[0].Item || repaired.Cursor != before.Cursor+1 {
		t.Fatalf("unexpected repair delta: %+v, %v", repaired, err)
	}
	if cursor := string(call(t, c, "imessage.cursor", nil)); cursor != "2" {
		t.Fatalf("repair changed the ordinary import cursor: %s", cursor)
	}
	item, err := c.Store.ItemByNativeID(c.ctx, "imessage/message/fixture/exact")
	if err != nil || item == nil || item.Summary != caption.renderedBody() {
		t.Fatalf("repair changed the visible local message: %+v, %v", item, err)
	}
}

func TestMacMessagesDiscoveryIsMacOnly(t *testing.T) {
	c, _ := newBareCore(t)
	found := func() *NetworkInfo {
		for _, n := range c.networkList() {
			if n.ID == "imessage" {
				return n
			}
		}
		return nil
	}
	if found() != nil {
		t.Fatal("iMessage surfaced without a Mac host")
	}
	c.cfg.MacHost = true
	entry := found()
	if entry == nil || entry.Capabilities == nil || entry.Capabilities.Broadcasts.Supported || len(entry.Flows) != 0 {
		t.Fatalf("invalid Mac iMessage capability: %+v", entry)
	}
}

func TestMacMessagesIngestUsesExactChatAndResumeCursor(t *testing.T) {
	c, _ := newBareCore(t)
	c.cfg.MacHost = true
	r := macMessage{Row: 1, GUID: "item1", Chat: "direct", Sender: "alice@example.com", Members: []string{"alice@example.com"}, Body: "Hello", Time: 1700000000000}
	group := r
	group.Chat, group.Group = "group", true
	group.Members = []string{"alice@example.com", "+16135550101"}
	out := call(t, c, "imessage.ingest", map[string]any{"rows": []macMessage{r, group}, "through": 2, "region": "CA"})
	if string(out) != "2" || string(call(t, c, "imessage.cursor", nil)) != "2" {
		t.Fatalf("cursor: %s", out)
	}
	for chat, kind := range map[string]string{"direct": "dm", "group": "group"} {
		item, err := c.Store.ItemByNativeID(c.ctx, "imessage/message/"+chat+"/item1")
		if err != nil || item == nil || item.SenderIdentityID == nil {
			t.Fatalf("item for %s: %+v %v", chat, item, err)
		}
		conv, err := c.Store.GetConversation(c.ctx, item.ConversationID)
		if err != nil || conv == nil || conv.Kind != kind || conv.UnreadCount != 0 {
			t.Fatalf("conversation: %+v %v", conv, err)
		}
		keys, err := c.Store.IdentityKeys(c.ctx, *item.SenderIdentityID)
		if err != nil || len(keys) != 1 || keys[0] != [2]string{"email", "alice@example.com"} {
			t.Fatalf("sender keys: %+v %v", keys, err)
		}
	}
	if resp := c.Call([]byte(`{"method":"imessage.ingest","params":{"after":0,"through":3}}`)); json.Valid(resp) {
		var r Response
		_ = json.Unmarshal(resp, &r)
		if r.OK {
			t.Fatalf("stale cursor accepted: %s", resp)
		}
	} else {
		t.Fatalf("invalid response: %s", resp)
	}
}

func TestMacCalendarWorkspaceIsReadOnly(t *testing.T) {
	c, _ := newBareCore(t)
	c.cfg.MacHost = true
	call(t, c, "calendar.device_sync", devicecalendar.Request{
		Network: devicecalendar.NetworkMac, Calendars: []devicecalendar.Calendar{
			{ID: "personal", AccountName: "fixture", AccountLabel: "Example", AccountType: "local", Name: "Personal", Access: 500, Visible: true},
		},
	})
	var result calendarWorkspace
	err := json.Unmarshal(call(t, c, "calendar.workspace", map[string]any{"profile_id": store.EverythingProfile}), &result)
	if err != nil || len(result.Calendars) != 1 || result.Calendars[0].Writable || !result.Calendars[0].Shown || result.DefaultID != "" {
		t.Fatalf("Mac workspace = %+v, %v", result, err)
	}
}

// A page records a chat's members once, and every one of its messages still gets its own sender.
func TestMacMessagesPageKeepsEachSenderAcrossRepeatedMembers(t *testing.T) {
	c, _ := newBareCore(t)
	c.cfg.MacHost = true
	members := []string{"alice@example.com", "bob@example.com"}
	row := func(n int64, sender string, fromMe bool) macMessage {
		return macMessage{Row: n, GUID: "item" + itoa64(n), Chat: "group", Group: true, Sender: sender, Members: members,
			FromMe: fromMe, Body: "Hello " + itoa64(n), Time: 1700000000000 + n}
	}
	rows := []macMessage{
		row(1, "alice@example.com", false), row(2, "bob@example.com", false), row(3, "", true),
		row(4, "alice@example.com", false), row(5, "bob@example.com", false),
	}
	other := row(6, "alice@example.com", false)
	other.Chat, other.Group, other.Members = "direct", false, members[:1]
	if out := call(t, c, "imessage.ingest", map[string]any{"rows": append(rows, other), "through": 6, "region": "CA"}); string(out) != "6" {
		t.Fatalf("cursor: %s", out)
	}
	senders := map[string][2]string{
		"group/item1": {"email", "alice@example.com"}, "group/item2": {"email", "bob@example.com"},
		"group/item4": {"email", "alice@example.com"}, "group/item5": {"email", "bob@example.com"},
		"direct/item6": {"email", "alice@example.com"},
	}
	convs := map[string]int64{}
	for native, want := range senders {
		item, err := c.Store.ItemByNativeID(c.ctx, "imessage/message/"+native)
		if err != nil || item == nil || item.SenderIdentityID == nil {
			t.Fatalf("item %s: %+v %v", native, item, err)
		}
		keys, err := c.Store.IdentityKeys(c.ctx, *item.SenderIdentityID)
		if err != nil || len(keys) != 1 || keys[0] != want {
			t.Fatalf("sender of %s: %+v %v, want %v", native, keys, err, want)
		}
		convs[strings.SplitN(native, "/", 2)[0]] = item.ConversationID
	}
	mine, err := c.Store.ItemByNativeID(c.ctx, "imessage/message/group/item3")
	if err != nil || mine == nil || !mine.FromMe || mine.SenderIdentityID != nil {
		t.Fatalf("own message: %+v %v", mine, err)
	}
	for chat, want := range map[string]int{"group": 2, "direct": 1} {
		ids, err := c.Store.ConversationIdentities(c.ctx, convs[chat])
		if err != nil || len(ids) != want {
			t.Fatalf("members of %s: %v %v, want %d", chat, ids, err, want)
		}
	}
}

// Messages writes phone handles in international form. They are the sender and a member of the chat,
// and join the person who already has the number.
func TestMacMessagesPhoneHandlesJoinExistingPeople(t *testing.T) {
	c, _ := newBareCore(t)
	c.cfg.MacHost = true
	known, _, err := c.Store.EnsureIdentity(c.ctx, "whatsapp", "16135550101", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Store.AddIdentityKey(c.ctx, known, "phone", "+16135550101"); err != nil {
		t.Fatal(err)
	}
	person, err := people.Resolve(c.ctx, c.Store, known)
	if err != nil {
		t.Fatal(err)
	}
	row := func(n int64, sender string) macMessage {
		return macMessage{Row: n, GUID: "phone" + itoa64(n), Chat: "phone-chat", Sender: sender, Members: []string{sender},
			Body: "Hello", Time: 1700000000000 + n}
	}
	// The same number with and without its country code, and a short code, which is no one's number.
	call(t, c, "imessage.ingest", map[string]any{"rows": []macMessage{
		row(1, "+16135550101"), row(2, "(613) 555-0101"), row(3, "72345")}, "through": 3, "region": "CA"})
	for n, want := range map[int64]bool{1: true, 2: true, 3: false} {
		item, err := c.Store.ItemByNativeID(c.ctx, "imessage/message/phone-chat/phone"+itoa64(n))
		if err != nil || item == nil || (item.SenderIdentityID != nil) != want {
			t.Fatalf("message %d: %+v %v, want a sender %t", n, item, err, want)
		}
		if !want {
			continue
		}
		if got, err := people.Resolve(c.ctx, c.Store, *item.SenderIdentityID); err != nil || got != person {
			t.Fatalf("message %d is from person %d, want %d: %v", n, got, person, err)
		}
	}
}
