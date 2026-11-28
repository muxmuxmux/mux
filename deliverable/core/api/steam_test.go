package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"

	"most/core/secrets"
	"most/core/store"
)

func TestSteamAccountAndMessageCopies(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	c, err := New(Config{DataDir: t.TempDir(), Networks: []string{"none"}, SteamAndroid: true, SecretsKey: key})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)

	const account = "steam/76561197960265770"
	const peer = "76561197960265771"
	creds := steamCredentials{AccountName: "alice-fixture", Token: "synthetic-token"}
	call(t, c, "steam.register", map[string]any{"id": account, "account": creds})
	var got steamCredentials
	if err = json.Unmarshal(call(t, c, "steam.credentials", map[string]string{"id": account}), &got); err != nil || got != creds {
		t.Fatalf("credential round trip failed: %v", err)
	}
	history := steamMessage{Peer: peer, Timestamp: 1700000000, Ordinal: 7, Text: "Hello", Backfill: true}
	var saved []*store.Item
	ingest := func(method string, message steamMessage) *store.Item {
		t.Helper()
		saved = nil
		if err := json.Unmarshal(call(t, c, method, map[string]any{"id": account, "messages": []steamMessage{message}}), &saved); err != nil ||
			len(saved) != 1 || saved[0] == nil {
			t.Fatalf("message ingestion failed: %v", err)
		}
		return saved[0]
	}
	first := ingest("steam.ingest", history)
	history.Backfill = false
	if dup := ingest("steam.ingest", history); dup.ID != first.ID {
		t.Fatal("live event duplicated history")
	}
	reply := steamMessage{Peer: peer, Timestamp: history.Timestamp, Ordinal: 8, Text: "Hi", Outgoing: true}
	sent := ingest("steam.sent", reply)
	if echo := ingest("steam.ingest", reply); echo.ID != sent.ID || !echo.FromMe {
		t.Fatal("echo duplicated sent item")
	}
	if target := call(t, c, "steam.target", map[string]int64{"conversation_id": first.ConversationID}); !json.Valid(target) ||
		string(target) != `{"id":"steam/76561197960265770","peer":"76561197960265771"}` {
		t.Fatalf("wrong target: %s", target)
	}
	if features, err := c.features(first.ConversationID); err != nil || !features.Chat || features.ReadReceipts {
		t.Fatalf("Steam text features: %+v, %v", features, err)
	}
	call(t, c, "account.remove", map[string]string{"account_id": account})
	if _, err := c.secrets.Get(steamSecretKey(account)); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("refresh token survived account removal: %v", err)
	}
}
