package api

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"most/core/store"
)

func TestDeviceSyncProjectedAccountCannotSend(t *testing.T) {
	sourceDir, replicaDir := t.TempDir(), t.TempDir()
	// Core uses its cache for process-wide temporary files.
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	open := func(dir string) *Core {
		t.Helper()
		core, err := New(Config{DataDir: dir, LogLevel: "warn"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(core.Shutdown)
		return core
	}
	call := func(core *Core, method string, params map[string]any) Response {
		t.Helper()
		req, err := json.Marshal(map[string]any{"method": method, "params": params})
		if err != nil {
			t.Fatal(err)
		}
		var response Response
		if err := json.Unmarshal(core.Call(req), &response); err != nil {
			t.Fatal(err)
		}
		return response
	}

	source, replica := open(sourceDir), open(replicaDir)
	ctx := t.Context()
	const accountID = "imessage:fixture"
	if err := source.Store.UpsertAccount(ctx, &store.Account{ID: accountID, Kind: "chat", Network: "imessage", RemoteName: "Fixture account"}); err != nil {
		t.Fatal(err)
	}
	convID, _, err := source.Store.EnsureConversation(ctx, "fixture-room", accountID, "dm")
	if err != nil {
		t.Fatal(err)
	}
	if err := source.Store.SetConversationTitle(ctx, convID, "Fixture conversation"); err != nil {
		t.Fatal(err)
	}
	inserted, err := source.Store.InsertItem(ctx, &store.Item{
		AccountID: accountID, ConversationID: convID, NativeID: "fixture-message",
		Kind: "message", EventType: "m.room.message", TS: 1234, Summary: "synthetic text",
		Payload: json.RawMessage(`{"msgtype":"m.text","body":"synthetic text"}`),
	}, false)
	if err != nil || !inserted {
		t.Fatalf("insert fixture: %t, %v", inserted, err)
	}
	batch, err := source.Store.DeviceSyncExport(ctx, 0, 10)
	if err != nil || len(batch.Changes) != 1 {
		t.Fatalf("projection: %d changes, %v", len(batch.Changes), err)
	}
	if err := replica.Store.DeviceSyncApply(ctx, "fixture-peer", batch); err != nil {
		t.Fatal(err)
	}
	response := call(replica, "accounts.list", nil)
	body, err := json.Marshal(response.Result)
	if err != nil || !response.OK {
		t.Fatalf("accounts.list failed: %v, %v", response.Error, err)
	}
	var views []AccountView
	if err := json.Unmarshal(body, &views); err != nil {
		t.Fatal(err)
	}
	var replicaID string
	for _, view := range views {
		if view.Account != nil && strings.HasPrefix(view.ID, "device-sync:") {
			replicaID = view.ID
			if view.CanReconnect || view.CanLogout || view.OutgoingSMTP || view.CanRemove {
				t.Fatal("projected account has provider actions")
			}
		}
	}
	if replicaID == "" {
		t.Fatal("projected account is missing from accounts.list")
	}
	var replicaConv int64
	if err := replica.Store.DB.QueryRowContext(ctx, "SELECT id FROM most_conversation WHERE account_id = ?", replicaID).Scan(&replicaConv); err != nil {
		t.Fatal(err)
	}
	response = call(replica, "channel.send", map[string]any{
		"conversation_id": replicaConv, "opened_account_id": replicaID, "text": "must not send",
	})
	if response.OK {
		t.Fatal("a projected conversation accepted a provider send")
	}
	var count int
	if err := replica.Store.DB.QueryRowContext(ctx, "SELECT count(*) FROM most_item WHERE account_id = ?", replicaID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("replica item count after denied send: %d, %v", count, err)
	}
}
