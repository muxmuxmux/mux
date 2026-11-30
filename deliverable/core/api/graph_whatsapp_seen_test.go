//go:build !no_whatsapp

package api

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"go.mau.fi/mautrix-whatsapp/pkg/waid"
	"go.mau.fi/whatsmeow/types"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/localmx"
	"most/core/networks"
	"most/core/store"
)

type statusReceiptFixtureLogin struct{ bridgev2.NetworkAPI }

func (statusReceiptFixtureLogin) IsLoggedIn() bool { return true }
func (statusReceiptFixtureLogin) Disconnect()      {}

func TestWhatsAppStorySeenUsesExactProfileAndBridgeReceiver(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	const network = "whatsapp"
	net, err := networks.Get(network)
	if err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.bridges[network] = &bridgeHandle{net: net}
	c.mu.Unlock()
	if err := c.startBridge(network); err != nil {
		t.Fatal(err)
	}
	h, err := c.bridge(network)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := h.br.GetUserByMXID(ctx, localmx.OwnerMXID)
	if err != nil {
		t.Fatal(err)
	}
	addLogin := func(id networkid.UserLoginID) *bridgev2.UserLogin {
		t.Helper()
		login, err := owner.NewLogin(ctx, &database.UserLogin{ID: id}, &bridgev2.NewLoginParams{
			LoadUserLogin: func(_ context.Context, login *bridgev2.UserLogin) error {
				login.Client = statusReceiptFixtureLogin{}
				return nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return login
	}
	first := addLogin("16135550100")
	second := addLogin("16135550102")
	account := localmx.AccountID(network, first.ID)
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: network,
		BridgeID: network, LoginID: string(first.ID)}); err != nil {
		t.Fatal(err)
	}
	portal := networkid.PortalKey{ID: "status@broadcast", Receiver: first.ID}
	wrongPortal := networkid.PortalKey{ID: portal.ID, Receiver: second.ID}
	for _, key := range []networkid.PortalKey{portal, wrongPortal} {
		if _, err := h.br.GetPortalByKey(ctx, key); err != nil {
			t.Fatal(err)
		}
	}
	conversation, _, err := c.Store.EnsureConversation(ctx, string(localmx.RoomIDFor(network, portal)), account, store.KindStoryFeed)
	if err != nil {
		t.Fatal(err)
	}
	const peer = "16135550101"
	ghost, err := h.br.GetGhostByID(ctx, peer)
	if err != nil {
		t.Fatal(err)
	}
	identity, _, err := c.Store.EnsureIdentity(ctx, network, peer, ghost.Intent.GetMXID().String())
	if err != nil {
		t.Fatal(err)
	}
	person, err := c.Store.DB.ExecContext(ctx, `INSERT INTO most_person (display_name, tier) VALUES ('Alice Example', 'engaged')`)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := person.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Store.DB.ExecContext(ctx, `INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (?, ?, 'auto')`, pid, identity); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().Add(-time.Minute)
	const eventID = "$fixture-whatsapp-story"
	if _, err := c.Store.InsertItem(ctx, &store.Item{AccountID: account, ConversationID: conversation,
		Kind: store.KindStory, NativeID: eventID, TS: stamp.UnixMilli(), SenderIdentityID: &identity,
		Payload: json.RawMessage(`{"msgtype":"m.text","body":"Fixture status"}`)}, false); err != nil {
		t.Fatal(err)
	}
	native := waid.MakeMessageID(types.StatusBroadcastJID, types.NewJID(peer, types.DefaultUserServer), "fixture-post")
	message := &database.Message{MXID: eventID, Room: wrongPortal, ID: native, SenderID: peer, SenderMXID: ghost.Intent.GetMXID(), Timestamp: stamp}
	if err := h.br.DB.Message.Insert(ctx, message); err != nil {
		t.Fatal(err)
	}
	profile, err := c.Store.CreateProfile(ctx, "Fixture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	original := networks.Graph.WhatsAppMarkStatusSeen
	defer func() { networks.Graph.WhatsAppMarkStatusSeen = original }()
	sends := 0
	networks.Graph.WhatsAppMarkStatusSeen = func(_ context.Context, login *bridgev2.UserLogin, id networkid.MessageID) networks.WhatsAppStoryReceipt {
		sends++
		if login != first || id != native {
			t.Fatalf("wrong receiving login or status ID: sends=%d", sends)
		}
		return networks.WhatsAppReceiptPrivate
	}
	const storyKey = "wa:" + eventID
	params := map[string]any{"profile_id": profile.ID, "key": storyKey}
	receipt := func() networks.WhatsAppStoryReceipt {
		t.Helper()
		var result struct {
			Outcome networks.WhatsAppStoryReceipt `json:"outcome"`
		}
		if err := json.Unmarshal(call(t, c, "graph.story.seen", params), &result); err != nil {
			t.Fatal(err)
		}
		return result.Outcome
	}
	if got := receipt(); got != networks.WhatsAppReceiptUnavailable || sends != 0 {
		t.Fatalf("profile outside the receiving account could send: outcome=%q writes=%d", got, sends)
	}
	if err := c.Store.SetAccountMember(ctx, profile.ID, account, true); err != nil {
		t.Fatal(err)
	}
	call(t, c, "graph.story.viewed", map[string]any{"profile_id": profile.ID, "key": storyKey, "person_id": pid})
	if got := receipt(); got != networks.WhatsAppReceiptUnavailable || sends != 0 {
		t.Fatalf("viewing or selecting another receiver could send: outcome=%q writes=%d", got, sends)
	}
	message.Room = portal
	if err := h.br.DB.Message.Update(ctx, message); err != nil {
		t.Fatal(err)
	}
	if got := receipt(); got != networks.WhatsAppReceiptPrivate || sends != 1 {
		t.Fatalf("exact explicit receipt did not report the private outcome: outcome=%q writes=%d", got, sends)
	}
}
