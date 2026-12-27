package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"most/core/appserver"
	"most/core/store"
)

func TestApplicationServerV1ReadsExactAccountAndProfileOverTLS(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	const accountID, otherAccount = "telegram:fixture", "telegram:other-fixture"
	for _, id := range []string{accountID, otherAccount} {
		if err := c.Store.UpsertAccount(ctx, &store.Account{ID: id, Kind: "chat", Network: "telegram"}); err != nil {
			t.Fatal(err)
		}
	}
	profile, err := c.Store.CreateProfile(ctx, "Fixture profile", "briefcase", "blue")
	if err != nil {
		t.Fatal(err)
	}
	add := func(account, name string, ts int64, visible bool) int64 {
		t.Helper()
		chat, _, err := c.Store.EnsureConversation(ctx, name, account, "group")
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Store.SetConversationTitle(ctx, chat, name); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Store.InsertItem(ctx, &store.Item{AccountID: account, ConversationID: chat, Kind: "message",
			NativeID: name + "/message", TS: ts, Summary: "Excluded body"}, false); err != nil {
			t.Fatal(err)
		}
		if visible {
			if err := c.Store.AssignThread(ctx, store.ConversationThreadID(chat), profile.ID); err != nil {
				t.Fatal(err)
			}
		}
		return chat
	}
	older := add(accountID, "older permitted", 1000, true)
	newer := add(accountID, "newer permitted", 2000, true)
	add(accountID, "outside profile", 3000, false)
	add(otherAccount, "outside account", 4000, true)

	snapshotDir := t.TempDir()
	path := filepath.Join(snapshotDir, "most.db")
	if _, err := c.Store.DB.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	read, closeInbox, err := OpenAppServerInbox(ctx, snapshotDir, profile.ID, accountID)
	if err != nil {
		t.Fatal(err)
	}
	defer closeInbox()
	if _, _, err := OpenAppServerInbox(ctx, snapshotDir, store.EverythingProfile, accountID); err == nil {
		t.Fatal("unbounded profile was accepted")
	}
	if _, _, err := OpenAppServerInbox(ctx, snapshotDir, profile.ID, "unbound"); err == nil {
		t.Fatal("unknown account was accepted")
	}
	if _, _, err := OpenAppServerInbox(ctx, t.TempDir(), profile.ID, accountID); err == nil {
		t.Fatal("missing snapshot was accepted")
	}
	db, err := openAppServerSnapshot(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE most_version SET version = 0`); err == nil {
		_ = db.Close()
		t.Fatal("the snapshot DB accepted a write")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	var bundled appserver.Info
	if err := json.Unmarshal(call(t, c, appserver.InfoMethod, nil), &bundled); err != nil {
		t.Fatal(err)
	}
	token := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
	digest, err := appserver.TokenDigest(token)
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewTLSServer(appserver.ReadOnlyHandler(digest, Version, "fixture-device", read))
	defer host.Close()
	send := func(path, auth, input string, status int) []byte {
		t.Helper()
		r, err := http.NewRequest(http.MethodPost, host.URL+path, strings.NewReader(input))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", auth)
		res, err := host.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != status || res.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("HTTP %d, want %d: %s (%v)", res.StatusCode, status, body, err)
		}
		return body
	}
	auth := "Bearer " + token
	var hello struct {
		Result appserver.Info `json:"result"`
	}
	if err := json.Unmarshal(send(appserver.Path, auth, `{"method":"server.info"}`, 200), &hello); err != nil {
		t.Fatal(err)
	}
	if hello.Result.ProtocolVersion != bundled.ProtocolVersion || hello.Result.CoreVersion != bundled.CoreVersion || hello.Result.DeviceID != "fixture-device" {
		t.Fatalf("local/HTTPS protocol mismatch: %+v / %+v", bundled, hello.Result)
	}
	var inbox struct {
		Result []appserver.Conversation `json:"result"`
	}
	body := send(appserver.Path, auth, `{"method":"server.inbox"}`, 200)
	if err := json.Unmarshal(body, &inbox); err != nil {
		t.Fatal(err)
	}
	if len(inbox.Result) != 2 || inbox.Result[0].ID != newer || inbox.Result[1].ID != older || strings.Contains(string(body), "Excluded body") {
		t.Fatalf("incorrect inbox projection %s", body)
	}
	send(appserver.Path, "", `{"method":"server.inbox"}`, 401)
	send(appserver.Path, "Bearer "+strings.Repeat("B", 43), `{"method":"server.inbox"}`, 401)
	send("/api/v2", auth, `{"method":"server.inbox"}`, 404)
	send(appserver.Path, auth, `{"method":"server.inbox","params":{"profile_id":"everything"}}`, 400)
	send(appserver.Path, auth, `{"method":"server.inbox","params":{"account_id":"telegram:other-fixture"}}`, 400)
	send(appserver.Path, auth, `{"method":"server.inbox","params":{"device_id":"another-device"}}`, 400)
	send(appserver.Path, auth, `{"method":"server.inbox","params":{"limit":51}}`, 400)
	send(appserver.Path, auth, `{"method":"channel.send"}`, 403)
	send(appserver.Path, auth, `{"method":"hub.list"}`, 403)
	send(appserver.Path, auth, `{"method":"server.inbox"}`+strings.Repeat(" ", 8<<10), 413)
	closeInbox()
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatalf("read-only app server changed the database: %v", err)
	}
	entries, err := os.ReadDir(snapshotDir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "most.db" {
		t.Fatalf("unexpected state under read-only data root: %v, %v", entries, err)
	}
	if err := os.WriteFile(path+"-wal", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := OpenAppServerInbox(ctx, snapshotDir, profile.ID, accountID); err == nil {
		t.Fatal("snapshot with a live sidecar was accepted")
	}
	linkDir := t.TempDir()
	if err := os.Symlink(path, filepath.Join(linkDir, "most.db")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := OpenAppServerInbox(ctx, linkDir, profile.ID, accountID); err == nil {
		t.Fatal("redirected snapshot path was accepted")
	}
}
