package api

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"

	"most/core/localmx"
	"most/core/networks"
	"most/core/store"
)

func chatSendItem(t *testing.T, c *Core, method string, params map[string]any) store.Item {
	t.Helper()
	var item store.Item
	if err := json.Unmarshal(call(t, c, method, params), &item); err != nil {
		t.Fatal(err)
	}
	return item
}

type chatSendTestClient struct{ mentionTestClient }

func (chatSendTestClient) GetCapabilities(context.Context, *bridgev2.Portal) *event.RoomFeatures {
	return &event.RoomFeatures{File: map[event.CapabilityMsgType]*event.FileFeatures{
		event.MsgFile: {MimeTypes: map[string]event.CapabilitySupportLevel{"text/plain": event.CapLevelFullySupported}},
	}}
}

func TestOpenedChatTextSendsThroughTheExactAccountAcrossProfiles(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	network, err := networks.Get("slack")
	if err != nil {
		t.Skip("Slack unavailable in this test build")
	}
	loginID := networkid.UserLoginID("fixture-opened-chat")
	account := localmx.AccountID("slack", loginID)
	otherAccount := localmx.AccountID("slack", "fixture-personal")
	for _, accountID := range []string{account, otherAccount} {
		if err = c.Store.UpsertAccount(ctx, &store.Account{ID: accountID, Kind: "chat", Network: "slack"}); err != nil {
			t.Fatal(err)
		}
	}
	profile, err := c.Store.CreateProfile(ctx, "Personal fixture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Store.SetAccountMember(ctx, profile.ID, otherAccount, true); err != nil {
		t.Fatal(err)
	}
	portalKey := networkid.PortalKey{ID: "fixture-work-room", Receiver: loginID}
	room := localmx.RoomIDFor("slack", portalKey)
	convID, _, err := c.Store.EnsureConversation(ctx, room.String(), account, "group")
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]any{"conversation_id": convID, "profile_id": profile.ID, "text": "An opened chat note"}
	if msg := callErr(c, "channel.send", params); !strings.Contains(msg, "outside the active profile") {
		t.Fatalf("scoped send returned %q", msg)
	}
	params["opened_account_id"] = otherAccount
	if msg := callErr(c, "channel.send", params); !strings.Contains(msg, "opened chat account changed") {
		t.Fatalf("substituted account returned %q", msg)
	}
	params["opened_account_id"] = account
	params["reply_to"] = "$not-in-opened-chat"
	if msg := callErr(c, "channel.send", params); !strings.Contains(msg, "reply does not belong") {
		t.Fatalf("invalid reply returned %q", msg)
	}
	delete(params, "reply_to")
	failed := chatSendItem(t, c, "channel.send", params)
	if failed.SendStatus != "failed" || !failed.CanRetrySend || failed.AccountID != account {
		t.Fatalf("offline send was not retained on its original route: %+v", failed)
	}
	c.mu.Lock()
	c.bridges["slack"] = &bridgeHandle{net: network}
	c.mu.Unlock()
	if err = c.startBridge("slack"); err != nil {
		t.Fatal(err)
	}
	h, err := c.bridge("slack")
	if err != nil {
		t.Fatal(err)
	}
	owner, err := h.br.GetUserByMXID(ctx, localmx.OwnerMXID)
	if err != nil {
		t.Fatal(err)
	}
	out := make(chan *event.MessageEventContent, 1)
	if _, err = owner.NewLogin(ctx, &database.UserLogin{ID: loginID}, &bridgev2.NewLoginParams{
		LoadUserLogin: func(_ context.Context, login *bridgev2.UserLogin) error {
			login.Client = chatSendTestClient{mentionTestClient{sent: out}}
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	portal, err := h.br.GetPortalByKey(ctx, portalKey)
	if err != nil {
		t.Fatal(err)
	}
	portal.MXID = room
	if err = portal.Save(ctx); err != nil {
		t.Fatal(err)
	}
	retry := map[string]any{"conversation_id": convID, "item_id": failed.ID, "profile_id": store.EverythingProfile, "opened_account_id": account}
	if msg := callErr(c, "channel.retry_send", retry); !strings.Contains(msg, "original chat route is unavailable in this profile") {
		t.Fatalf("retry from a different submission profile returned %q", msg)
	}
	retry["profile_id"] = profile.ID
	item := chatSendItem(t, c, "channel.retry_send", retry)
	if item.ID != failed.ID || item.AccountID != account || item.NativeID == failed.NativeID {
		t.Fatalf("retry left the original route or timeline row: %+v", item)
	}
	select {
	case msg := <-out:
		if msg.Body != "An opened chat note" {
			t.Fatalf("unexpected retried text: %q", msg.Body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("opened-chat retry did not reach the original adapter")
	}
}

func TestChatSendRestartsAndRetriesTheExactOriginalBridgeRoute(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	cfg := Config{DataDir: dir, LogLevel: "warn", Networks: []string{"none"}}
	newCore := func() *Core {
		t.Helper()
		ready := make(chan struct{}, 1)
		cfg.OnEvent = func(data []byte) {
			var evt struct{ Type string }
			if json.Unmarshal(data, &evt) == nil && evt.Type == "core.ready" {
				ready <- struct{}{}
			}
		}
		core, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-ready:
		case <-time.After(10 * time.Second):
			core.Shutdown()
			t.Fatal("Core did not become ready")
		}
		return core
	}
	network, err := networks.Get("slack")
	if err != nil {
		t.Skip("Slack unavailable in this test build")
	}
	loginID := networkid.UserLoginID("fixture-retry")
	account := localmx.AccountID("slack", loginID)
	portalKey := networkid.PortalKey{ID: "fixture-room", Receiver: loginID}
	room := localmx.RoomIDFor("slack", portalKey)
	var failed, attachment, pending store.Item
	var convID int64
	func() {
		c := newCore()
		defer c.Shutdown()
		if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: "slack"}); err != nil {
			t.Fatal(err)
		}
		var err error
		convID, _, err = c.Store.EnsureConversation(ctx, room.String(), account, "group")
		if err != nil {
			t.Fatal(err)
		}
		failed = chatSendItem(t, c, "channel.send", map[string]any{"conversation_id": convID, "text": "An original note"})
		path := filepath.Join(t.TempDir(), "note.txt")
		if err = os.WriteFile(path, []byte("Original file bytes"), 0o600); err != nil {
			t.Fatal(err)
		}
		attachment = chatSendItem(t, c, "channel.send_media", map[string]any{
			"conversation_id": convID, "path": path, "kind": "file", "name": "note.txt", "mime": "text/plain",
		})
		if err = os.Remove(path); err != nil {
			t.Fatal(err)
		}
		for _, msg := range []store.Item{failed, attachment} {
			if msg.ID == 0 || msg.SendStatus != "failed" || !msg.CanRetrySend {
				t.Fatalf("offline message was not recorded: %+v", msg)
			}
		}
		if attachment.BlobRef == "" {
			t.Fatal("failed media has no retained blob")
		}
		if ok, err := c.Store.ClaimChatSendRetry(ctx, &failed, "$fixture-lost-outcome"); err != nil || !ok {
			t.Fatalf("could not seed interrupted attempt: %v, %v", ok, err)
		}
		pending = chatSendItem(t, c, "channel.send", map[string]any{"conversation_id": convID, "text": "A later note"})
	}()
	c := newCore()
	defer c.Shutdown()
	got, err := c.Store.GetItem(ctx, failed.ID)
	if err != nil || got == nil || got.SendStatus != "uncertain" || got.CanRetrySend || got.Summary != failed.Summary {
		t.Fatalf("lost outcome was made retryable or disappeared: %+v, %v", got, err)
	}
	got, err = c.Store.GetItem(ctx, attachment.ID)
	if err != nil || got == nil || got.SendStatus != "failed" || !got.CanRetrySend || got.BlobRef != attachment.BlobRef {
		t.Fatalf("definite failed attachment was lost: %+v, %v", got, err)
	}
	got, err = c.Store.GetItem(ctx, pending.ID)
	if err != nil || got == nil || got.SendStatus != "failed" || !got.CanRetrySend {
		t.Fatalf("newer definite failure was lost: %+v, %v", got, err)
	}
	if msg := callErr(c, "channel.retry_send", map[string]any{"conversation_id": convID, "item_id": attachment.ID,
		"profile_id": store.GlobalProfile}); msg == "" {
		t.Fatal("a different profile could retry an original attempt")
	}
	c.mu.Lock()
	c.bridges["slack"] = &bridgeHandle{net: network}
	c.mu.Unlock()
	if err = c.startBridge("slack"); err != nil {
		t.Fatal(err)
	}
	h, err := c.bridge("slack")
	if err != nil {
		t.Fatal(err)
	}
	owner, err := h.br.GetUserByMXID(ctx, localmx.OwnerMXID)
	if err != nil {
		t.Fatal(err)
	}
	out := make(chan *event.MessageEventContent, 3)
	if _, err = owner.NewLogin(ctx, &database.UserLogin{ID: loginID}, &bridgev2.NewLoginParams{
		LoadUserLogin: func(_ context.Context, login *bridgev2.UserLogin) error {
			login.Client = chatSendTestClient{mentionTestClient{sent: out}}
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	portal, err := h.br.GetPortalByKey(ctx, portalKey)
	if err != nil {
		t.Fatal(err)
	}
	portal.MXID = room
	if err = portal.Save(ctx); err != nil {
		t.Fatal(err)
	}
	retry := map[string]any{"conversation_id": convID, "item_id": attachment.ID}
	item := chatSendItem(t, c, "channel.retry_send", retry)
	chatSendItem(t, c, "channel.retry_send", retry)
	if item.NativeID == attachment.NativeID || item.ID != attachment.ID || item.BlobRef != attachment.BlobRef {
		t.Fatalf("retry replaced the timeline row or content: %+v", item)
	}
	select {
	case msg := <-out:
		if msg.Body != "note.txt" || string(msg.URL) != string(c.blobs.URI(attachment.BlobRef)) {
			t.Fatalf("wrong media sent from retry: %+v", msg)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("valid retry did not reach the original adapter")
	}
	if id, err := c.Store.SetItemSendStatus(ctx, attachment.NativeID, "failed", "stale"); err != nil || id != 0 {
		t.Fatalf("stale status wrote into the current attempt: %d %v", id, err)
	}
	if got := chatSendItem(t, c, "channel.retry_send", map[string]any{"conversation_id": convID, "item_id": failed.ID}); got.SendStatus != "uncertain" {
		t.Fatal("an uncertain item was retried")
	}
	select {
	case <-out:
		t.Fatal("the same failed item was dispatched twice or an uncertain item was dispatched")
	case <-time.After(60 * time.Millisecond):
	}
}
