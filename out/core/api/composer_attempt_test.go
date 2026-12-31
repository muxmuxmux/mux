package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/localmx"
	"most/core/store"
)

func TestComposerAttemptCorrelatesTextAndMediaWithoutAnExtraQueueRow(t *testing.T) {
	c, _ := newBareCore(t)
	account := localmx.AccountID("slack", "fixture-attempt")
	if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: account, Network: "slack", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	room := localmx.RoomIDFor("slack", networkid.PortalKey{ID: "fixture-room", Receiver: "fixture-attempt"})
	conv, _, err := c.Store.EnsureConversation(c.ctx, room.String(), account, "group")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "fixture.txt")
	if err = os.WriteFile(path, []byte("Fixture note"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct {
		method, token string
		params        map[string]any
	}{
		{"channel.send", "11111111111111111111111111111111", map[string]any{"text": "Fixture note"}},
		{"channel.send_media", "22222222222222222222222222222222", map[string]any{
			"kind": "file", "path": path, "mime": "text/plain", "name": "fixture.txt",
		}},
	} {
		fixture.params["conversation_id"] = conv
		fixture.params["client_send_id"] = fixture.token
		fixture.params["expected_account_id"] = "slack:wrong"
		params, err := json.Marshal(fixture.params)
		if err != nil {
			t.Fatal(err)
		}
		request, err := json.Marshal(Request{Method: fixture.method, Params: params})
		if err != nil {
			t.Fatal(err)
		}
		var rejected Response
		if err := json.Unmarshal(c.Call(request), &rejected); err != nil || rejected.OK || rejected.ErrorCode != "composer_not_queued" {
			t.Fatalf("wrong route response: %+v, %v", rejected, err)
		}
		fixture.params["expected_account_id"] = account
		saved := chatSendItem(t, c, fixture.method, fixture.params)
		native := "$composer-" + fixture.token + ":" + localmx.ServerName
		if saved.NativeID != native || saved.ConversationID != conv || saved.AccountID != account || saved.SendStatus != "failed" {
			t.Fatalf("expected one offline durable attempt: %+v", saved)
		}
		callErr(c, fixture.method, fixture.params)
		item, err := c.Store.ItemByNativeID(c.ctx, native)
		if err != nil || item == nil || item.ID != saved.ID {
			t.Fatalf("duplicate replaced the original: %+v, %v", item, err)
		}
	}
}
