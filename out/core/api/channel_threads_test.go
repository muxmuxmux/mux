package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"most/core/localmx"
	"most/core/networks"
	"most/core/store"
)

type channelThreadTestClient struct {
	mentionTestClient
	sends chan *bridgev2.MatrixMessage
}

func (channelThreadTestClient) GetCapabilities(context.Context, *bridgev2.Portal) *event.RoomFeatures {
	return &event.RoomFeatures{Thread: event.CapLevelFullySupported}
}

func (cl channelThreadTestClient) HandleMatrixMessage(_ context.Context, msg *bridgev2.MatrixMessage) (*bridgev2.MatrixMessageResponse, error) {
	cl.sends <- msg
	return &bridgev2.MatrixMessageResponse{DB: &database.Message{ID: "fixture-exact-thread-reply"}}, nil
}

func TestChannelThreadDispatchUsesExactRootAndRefusesStaleAndOutOfScopeTargets(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	network, err := networks.Get("slack")
	if err != nil {
		t.Skip("Slack unavailable in this test build")
	}
	const login = networkid.UserLoginID("fixture-threads")
	account := localmx.AccountID("slack", login)
	if err = c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: "slack"}); err != nil {
		t.Fatal(err)
	}
	portalKey := networkid.PortalKey{ID: "fixture-channel", Receiver: login}
	room := localmx.RoomIDFor("slack", portalKey)
	convID, _, err := c.Store.EnsureConversation(ctx, string(room), account, "group")
	if err != nil {
		t.Fatal(err)
	}
	otherKey := networkid.PortalKey{ID: "fixture-other", Receiver: login}
	const parent, removed, wrong, orphan = "$fixture-parent", "$fixture-removed", "$fixture-other", "$fixture-unloaded"
	insert := func(native, relation, target, payload string) {
		t.Helper()
		it := &store.Item{AccountID: account, ConversationID: convID, NativeID: native, Kind: "message",
			EventType: event.EventMessage.Type, RelationType: relation, RelatesTo: target, TS: time.Now().UnixMilli(),
			Payload: json.RawMessage(payload)}
		if ok, err := c.Store.InsertItem(ctx, it, false); err != nil || !ok {
			t.Fatalf("insert %q: %v, %v", native, ok, err)
		}
	}
	for _, root := range []string{parent, removed, wrong} {
		insert(root, "", "", `{"msgtype":"m.text","body":"Fixture parent"}`)
	}
	insert("$fixture-redaction", "redaction", removed, "{}")
	insert("$fixture-orphan-reply", "", "", `{"m.relates_to":{"rel_type":"m.thread","event_id":"$fixture-unloaded"}}`)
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
	sends := make(chan *bridgev2.MatrixMessage, 1)
	if _, err = owner.NewLogin(ctx, &database.UserLogin{ID: login}, &bridgev2.NewLoginParams{
		LoadUserLogin: func(_ context.Context, entry *bridgev2.UserLogin) error {
			entry.Client = channelThreadTestClient{sends: sends}
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []networkid.PortalKey{portalKey, otherKey} {
		portal, err := h.br.GetPortalByKey(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		portal.MXID = localmx.RoomIDFor("slack", key)
		if err := portal.Save(ctx); err != nil {
			t.Fatal(err)
		}
	}
	const sender = networkid.UserID("fixture-thread-sender")
	ghost, err := h.br.GetGhostByID(ctx, sender)
	if err != nil {
		t.Fatal(err)
	}
	for root, key := range map[string]networkid.PortalKey{parent: portalKey, removed: portalKey, wrong: otherKey} {
		if err := h.br.DB.Message.Insert(ctx, &database.Message{
			ID: networkid.MessageID("native-" + root), MXID: id.EventID(root), Room: key,
			SenderID: sender, SenderMXID: ghost.Intent.GetMXID(), Timestamp: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	profile, err := c.Store.CreateProfile(ctx, "Another profile", "", "")
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]any{"conversation_id": convID, "root_id": parent, "profile_id": profile.ID, "text": "A fixture reply"}
	if msg := callErr(c, "channel.thread_send", params); !strings.Contains(msg, "outside the active profile") {
		t.Fatalf("profile boundary = %q", msg)
	}
	params["profile_id"] = store.EverythingProfile
	for _, root := range []string{orphan, wrong, removed} {
		params["root_id"] = root
		if msg := callErr(c, "channel.thread_send", params); !strings.Contains(msg, "original message is unavailable") {
			t.Fatalf("unsafe root %q was not rejected: %q", root, msg)
		}
	}
	params["root_id"] = orphan
	var page channelThreadPage
	if err := json.Unmarshal(call(t, c, "channel.thread_items", params), &page); err != nil ||
		page.Parent != nil || len(page.Replies) != 1 || page.CanSend {
		t.Fatalf("orphan history = %+v, %v", page, err)
	}
	params["root_id"] = parent
	sent := chatSendItem(t, c, "channel.thread_send", params)
	if sent.ChannelThreadRoot != parent || sent.AccountID != account {
		t.Fatalf("outbox lost the root or account: %+v", sent)
	}
	select {
	case msg := <-sends:
		if msg.ThreadRoot == nil || msg.ThreadRoot.ID != "native-"+parent || msg.Portal.PortalKey != portalKey ||
			msg.ReplyTo != nil || msg.Content.Body != "A fixture reply" {
			t.Fatalf("unexpected dispatch: %+v", msg)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not dispatch a thread reply")
	}
}
