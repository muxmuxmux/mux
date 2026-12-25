package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"most/core/outbound"
	"most/core/store"
)

// broadcastPassCore is c's queue with a runner of its own, so a test can run a pass without waiting
// for the background start to have made c's runner.
func broadcastPassCore(c *Core) *Core {
	return &Core{Store: c.Store, ctx: c.ctx, log: c.log, broadcasts: outbound.NewRunner(c.Store, (*broadcastSender)(c))}
}

// broadcastPerson makes a person with one WhatsApp 1:1; with messages, the 1:1 already holds one.
func broadcastPerson(t *testing.T, c *Core, name, native string, messages bool) int64 {
	t.Helper()
	ctx := context.Background()
	_ = c.Store.UpsertAccount(ctx, &store.Account{ID: "whatsapp:1", Kind: "chat", Network: "whatsapp"})
	ident, _, err := c.Store.EnsureIdentity(ctx, "whatsapp", native, "@whatsapp_"+native+":most.local")
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Store.DB.Exec(`INSERT INTO most_person (display_name) VALUES (?)`, name)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := res.LastInsertId()
	_, _ = c.Store.DB.Exec(`INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (?, ?, 'auto')`, pid, ident)
	conv, _, _ := c.Store.EnsureConversation(ctx, "!dm-"+native+":most.local", "whatsapp:1", "dm")
	_ = c.Store.AddConversationIdentity(ctx, conv, ident)
	_, _ = c.Store.DB.Exec(`UPDATE most_conversation SET thread_kind = 'person', thread_person_id = ?, last_activity_ts = 1 WHERE id = ?`, pid, conv)
	if messages {
		if _, err = c.Store.InsertItem(ctx, &store.Item{AccountID: "whatsapp:1", ConversationID: conv, Kind: "message",
			NativeID: "$" + native, TS: time.Now().Add(-time.Hour).UnixMilli(), Summary: "hello"}, false); err != nil {
			t.Fatal(err)
		}
	}
	return pid
}

func callErr(c *Core, method string, params any) string {
	raw, _ := json.Marshal(map[string]any{"method": method, "params": params})
	var resp Response
	_ = json.Unmarshal(c.Call(raw), &resp)
	return resp.Error
}

func TestBroadcastPreviewConfirmAndOfflineQueue(t *testing.T) {
	c, _ := newBareCore(t)
	nadja := broadcastPerson(t, c, "Nadja Bell", "1", true)
	fresh := broadcastPerson(t, c, "Fresh Contact", "2", false)
	group := groupConversation(t, c, "!fords:most.local", "Fords")
	gtid := fmt.Sprintf("c:%d", group)

	// A label holding Nadja and the group is a recipient list, merged with the picked persons.
	var label store.Label
	_ = json.Unmarshal(call(t, c, "labels.create", map[string]any{"name": "Friends", "color": "green"}), &label)
	call(t, c, "thread.set_labels", map[string]any{"thread_id": fmt.Sprintf("p:%d", nadja), "label_ids": []int64{label.ID}})
	call(t, c, "thread.set_labels", map[string]any{"thread_id": gtid, "label_ids": []int64{label.ID}})

	var pv broadcastPreview
	_ = json.Unmarshal(call(t, c, "broadcast.preview", map[string]any{
		"person_ids": []int64{nadja, fresh}, "label_ids": []int64{label.ID}, "body": "Hi {first_name}, party on Friday?",
	}), &pv)
	if len(pv.Recipients) != 3 || pv.Eligible != 2 {
		t.Fatalf("preview = %+v", pv)
	}
	byName := map[string]*broadcastPreviewRecipient{}
	for _, r := range pv.Recipients {
		byName[r.Name] = r
	}
	if r := byName["Nadja Bell"]; !r.Eligible || r.Text != "Hi Nadja, party on Friday?" || r.Network != "whatsapp" || len(r.Channels) != 1 {
		t.Fatalf("nadja = %+v", r)
	}
	if r := byName["Fresh Contact"]; r.Eligible || !strings.Contains(r.Reason, "No messages") {
		t.Fatalf("a contact with no prior conversation is eligible: %+v", r)
	}
	if r := byName["Fords"]; !r.Eligible || r.Kind != "group" || r.Text != "Hi everyone, party on Friday?" {
		t.Fatalf("group = %+v", r)
	}

	recipients := []map[string]any{}
	for _, name := range []string{"Nadja Bell", "Fords"} {
		r := byName[name]
		recipients = append(recipients, map[string]any{"thread_id": r.ThreadID, "conversation_id": r.ConversationID})
	}
	body := "Hi {first_name}, party on Friday?"
	// Nothing is created without the review's confirmation.
	if e := callErr(c, "broadcast.create", map[string]any{"body": body, "recipients": recipients}); !strings.Contains(e, "confirmed") {
		t.Fatalf("unconfirmed broadcast: %q", e)
	}
	// A recipient with no prior conversation refuses the whole broadcast.
	bad := append([]map[string]any{{"thread_id": byName["Fresh Contact"].ThreadID, "conversation_id": byName["Fresh Contact"].Channels[0].ConversationID}}, recipients...)
	if e := callErr(c, "broadcast.create", map[string]any{"body": body, "recipients": bad, "confirmed": true}); !strings.Contains(e, "cannot get this broadcast") {
		t.Fatalf("ineligible recipient accepted: %q", e)
	}
	var broadcasts []store.Broadcast
	_ = json.Unmarshal(call(t, c, "broadcast.list", nil), &broadcasts)
	if len(broadcasts) != 0 {
		t.Fatal("a refused broadcast was stored")
	}

	var b store.Broadcast
	_ = json.Unmarshal(call(t, c, "broadcast.create", map[string]any{"body": body, "recipients": recipients, "confirmed": true}), &b)
	if b.Total != 2 || b.Queued != 2 || b.Recipients[0].Text != "Hi Nadja, party on Friday?" {
		t.Fatalf("broadcast = %+v", b)
	}
	// No network runs in this core, so a pass over the queue leaves it waiting instead of failing.
	broadcastPassCore(c).broadcastQueuePass("")
	_ = json.Unmarshal(call(t, c, "broadcast.get", map[string]any{"broadcast_id": b.ID}), &b)
	if b.Queued != 2 || b.Failed != 0 {
		t.Fatalf("offline broadcast = %+v", b)
	}
	_ = json.Unmarshal(call(t, c, "broadcast.stop", map[string]any{"broadcast_id": b.ID}), &b)
	if b.Cancelled != 2 || b.Queued != 0 {
		t.Fatalf("stopped broadcast = %+v", b)
	}
}

// TestBroadcastQueuePassReportsOnlyChangesAndIdlesWhenEmpty (architecture.md "Timers and
// wake-ups"): a pass over an empty queue asks for no further pass, so the loop sleeps until new
// work wakes it, and a pass that left the queued recipients as they were reports no change, so a
// recipient waiting for its account does not make the screens reload at every recheck.
func TestBroadcastQueuePassReportsOnlyChangesAndIdlesWhenEmpty(t *testing.T) {
	c, _ := newBareCore(t)
	queue := broadcastPassCore(c)
	if state, changed, wait := queue.broadcastQueuePass(""); state != "" || changed || wait != 0 {
		t.Fatalf("empty queue: state %q, changed %v, next pass in %v", state, changed, wait)
	}
	alice := broadcastPerson(t, c, "Alice Adams", "alice-fixture", true)
	cvs, _, err := c.Store.PersonConversations(c.ctx, alice)
	if err != nil || len(cvs) != 1 {
		t.Fatalf("fixture channel: %v", err)
	}
	recipients := []map[string]any{{"thread_id": store.PersonThreadID(alice), "conversation_id": cvs[0].ID}}
	var b store.Broadcast
	_ = json.Unmarshal(call(t, c, "broadcast.create", map[string]any{"body": "Hello", "recipients": recipients, "confirmed": true}), &b)
	if b.Queued != 1 {
		t.Fatalf("broadcast = %+v", b)
	}
	// No network runs in this core, so the recipient waits for its account.
	state, changed, wait := queue.broadcastQueuePass("")
	if state == "" || !changed || wait <= 0 || wait > time.Minute {
		t.Fatalf("new recipient: state %q, changed %v, next pass in %v", state, changed, wait)
	}
	again, changed, wait := queue.broadcastQueuePass(state)
	if again != state || changed || wait <= 0 || wait > time.Minute {
		t.Fatalf("waiting recipient: state %q after %q, changed %v, next pass in %v", again, state, changed, wait)
	}
	_ = json.Unmarshal(call(t, c, "broadcast.stop", map[string]any{"broadcast_id": b.ID}), &b)
	if b.Cancelled != 1 {
		t.Fatalf("stopped broadcast = %+v", b)
	}
	if state, changed, wait = queue.broadcastQueuePass(again); state != "" || !changed || wait != 0 {
		t.Fatalf("emptied queue: state %q, changed %v, next pass in %v", state, changed, wait)
	}
}

// TestBroadcastLoopAnnouncesARecipientSettledInOnePass: a new recipient that is settled in the pass
// its wake starts leaves the queue empty before and after that pass, and is announced all the same.
func TestBroadcastLoopAnnouncesARecipientSettledInOnePass(t *testing.T) {
	c, events := newBareCore(t)
	// The chat does not exist, so the pass marks the recipient failed without a send.
	id, err := c.Store.CreateBroadcast(c.ctx, "Hello", []*store.BroadcastRecipient{
		{ThreadKey: "alice-fixture", ConversationID: 9_999, Network: "whatsapp", Name: "Alice Adams", Text: "Hello"}})
	if err != nil {
		t.Fatal(err)
	}
	c.wakeBroadcasts()
	waitUntil(t, func() bool {
		b, err := c.Store.GetBroadcast(c.ctx, id)
		if err != nil || b == nil || b.Failed != 1 {
			return false
		}
		for _, evt := range events() {
			if evt["type"] == "broadcasts.changed" {
				return true
			}
		}
		return false
	})
}
