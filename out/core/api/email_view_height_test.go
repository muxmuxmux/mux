package api

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"most/core/sources/gmail"
	"most/core/store"
)

// Heights of one email reported at the same moment are all kept, and so is the rest of what is
// stored of the email (email.md, Rendering).
func TestEmailViewHeightsReportedAtOnceAreAllKept(t *testing.T) {
	c, _ := newBareCore(t)
	const accountID = "gmail:alice@example.com"
	if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: accountID, Kind: "email", Network: gmail.Network, LoginID: "alice@example.com"}); err != nil {
		t.Fatal(err)
	}
	convID, _, err := c.Store.EnsureConversation(c.ctx, accountID+"/thread/1", accountID, "email_thread")
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(gmail.Payload{MessageID: "m1@example.com", Subject: "Lunch <today> & tomorrow", Text: "At noon?",
		From: gmail.Address{Name: "Bob", Addr: "bob@example.com"}, Seen: true, Starred: true, Labels: []string{`\Inbox`, "Friends"}})
	item := &store.Item{AccountID: accountID, ConversationID: convID, Kind: "email", NativeID: accountID + "/msg/1",
		TS: c.now().UnixMilli(), Summary: "Lunch", Payload: payload}
	if _, err = c.Store.InsertItem(c.ctx, item, false); err != nil {
		t.Fatal(err)
	}
	var itemID int64
	if err = c.Store.DB.QueryRow(`SELECT id FROM most_item WHERE native_id = ?`, item.NativeID).Scan(&itemID); err != nil {
		t.Fatal(err)
	}

	const reports = 24
	release := make(chan struct{})
	errs := make(chan string, reports)
	var wg sync.WaitGroup
	for i := 0; i < reports; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-release
			raw, _ := json.Marshal(map[string]any{"method": "email.view_height", "params": map[string]any{
				"item_id": itemID, "key": fmt.Sprintf("main/%d", i), "width": 360, "height": 400 + i, "zoom": 60}})
			var resp Response
			if err := json.Unmarshal(c.Call(raw), &resp); err != nil || !resp.OK {
				errs <- fmt.Sprintf("report %d: %v %s", i, err, resp.Error)
			}
		}()
	}
	close(release)
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}

	it, err := c.Store.GetItem(c.ctx, itemID)
	if err != nil || it == nil {
		t.Fatalf("the email is gone: %v", err)
	}
	got, err := gmail.DecodePayload(it.Payload)
	if err != nil {
		t.Fatalf("the stored email no longer reads: %v\n%s", err, it.Payload)
	}
	for i := 0; i < reports; i++ {
		if h := got.ViewHeights[fmt.Sprintf("main/%d", i)]; h != (gmail.ViewHeight{Width: 360, Height: 400 + i, Zoom: 60}) {
			t.Errorf("height %d was lost or changed: %+v", i, h)
		}
	}
	got.ViewHeights = nil
	if after, _ := json.Marshal(got); string(after) != string(payload) {
		t.Fatalf("the rest of the email changed:\n got %s\nwant %s", after, payload)
	}

	// A later height replaces the whole earlier one: this one needs no zoom.
	call(t, c, "email.view_height", map[string]any{"item_id": itemID, "key": "main/0", "width": 800, "height": 300})
	if it, err = c.Store.GetItem(c.ctx, itemID); err != nil {
		t.Fatal(err)
	}
	if got, err = gmail.DecodePayload(it.Payload); err != nil || got.ViewHeights["main/0"] != (gmail.ViewHeight{Width: 800, Height: 300}) {
		t.Fatalf("the later height was not stored as reported: %+v, %v", got.ViewHeights["main/0"], err)
	}
}
