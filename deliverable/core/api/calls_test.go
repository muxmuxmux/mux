package api

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/networks"
	"most/core/store"
)

// TestWhatsAppMissedCall rings a WhatsApp DM with a fake call item, then sends whatsmeow's
// CallTerminate without CallAccept: a missed-call item follows.
func TestWhatsAppMissedCall(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	core, err := New(Config{DataDir: dir, LogLevel: "warn", Networks: []string{"whatsapp"}})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Shutdown()
	var mu sync.Mutex
	var events []map[string]any
	core.SetEventHandler(func(data []byte) {
		var m map[string]any
		if json.Unmarshal(data, &m) == nil && m["type"] == "item.added" {
			mu.Lock()
			events = append(events, m)
			mu.Unlock()
		}
	})
	ctx := core.ctx
	const account = "whatsapp:4210000"
	if err = core.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: "whatsapp"}); err != nil {
		t.Fatal(err)
	}
	convID, _, err := core.Store.EnsureConversation(ctx, "!whatsapp.x.y:most.local", account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	ring := &store.Item{
		AccountID: account, ConversationID: convID, Kind: "call", NativeID: "$ring", EventType: "m.room.message",
		TS: time.Now().UnixMilli(), Summary: "Incoming voice call",
		Payload: json.RawMessage(`{"msgtype":"m.text","body":"Incoming call. Use the WhatsApp app to answer.","com.beeper.action_message":{"type":"call"}}`),
	}
	if _, err = core.Store.InsertItem(ctx, ring, true); err != nil {
		t.Fatal(err)
	}
	(*sink)(core).ItemAdded(ctx, ring, true)
	login := &bridgev2.UserLogin{UserLogin: &database.UserLogin{ID: networkid.UserLoginID("4210000")}}
	core.onCallEvent(networks.CallEvent{Network: "whatsapp", Login: login, Kind: "terminate", CallID: "C1", Reason: "timeout", TS: time.Now()})

	mu.Lock()
	defer mu.Unlock()
	if len(events) != 2 {
		t.Fatalf("want ring and missed events, got %d", len(events))
	}
	ringCall, _ := events[0]["call"].(map[string]any)
	if ringCall["state"] != "ringing" || ringCall["type"] != "voice" {
		t.Errorf("ring details: %v", events[0]["call"])
	}
	missed, _ := events[1]["item"].(map[string]any)
	call, _ := events[1]["call"].(map[string]any)
	if missed["kind"] != "call" || !strings.HasPrefix(missed["summary"].(string), "Missed voice call") || call["state"] != "missed" || events[1]["notify"] != true {
		t.Errorf("missed item: %v %v", missed, call)
	}
}
