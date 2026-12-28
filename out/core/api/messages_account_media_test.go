package api

import (
	"context"
	"strings"
	"testing"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"

	"most/core/localmx"
	"most/core/networks"
	"most/core/store"
)

// messagesAccountMediaClient is a connected login whose chats take photos and locations.
type messagesAccountMediaClient struct{ mentionTestClient }

func (messagesAccountMediaClient) GetCapabilities(context.Context, *bridgev2.Portal) *event.RoomFeatures {
	return &event.RoomFeatures{
		File: map[event.CapabilityMsgType]*event.FileFeatures{
			event.MsgImage: {MimeTypes: map[string]event.CapabilitySupportLevel{"image/jpeg": event.CapLevelFullySupported}},
		},
		LocationMessage: event.CapLevelFullySupported,
	}
}

// A chat whose own account is not connected is offered nothing from another connected account of
// the same network, so nothing sent in it can be checked against, or leave through, that account
// (chat-networks.md "Sending media"). Fictional accounts and points.
func TestDisconnectedChatNeverOffersAnotherAccountsMedia(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	network, err := networks.Get("slack")
	if err != nil {
		t.Skip("Slack unavailable in this test build")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	c.mu.Lock()
	c.bridges["slack"] = &bridgeHandle{net: network}
	c.mu.Unlock()
	must(c.startBridge("slack"))
	h, err := c.bridge("slack")
	must(err)
	owner, err := h.br.GetUserByMXID(ctx, localmx.OwnerMXID)
	must(err)
	// Only the other account is connected; the chat's own account has no login.
	_, err = owner.NewLogin(ctx, &database.UserLogin{ID: "fixture-other"}, &bridgev2.NewLoginParams{
		LoadUserLogin: func(_ context.Context, login *bridgev2.UserLogin) error {
			login.Client = messagesAccountMediaClient{}
			return nil
		},
	})
	must(err)
	account, otherAccount := localmx.AccountID("slack", "fixture-own"), localmx.AccountID("slack", "fixture-other")
	for _, id := range []string{account, otherAccount} {
		must(c.Store.UpsertAccount(ctx, &store.Account{ID: id, Kind: "chat", Network: "slack"}))
	}
	room := localmx.RoomIDFor("slack", networkid.PortalKey{ID: "fixture-dm", Receiver: "fixture-own"})
	conv, _, err := c.Store.EnsureConversation(ctx, room.String(), account, "dm")
	must(err)

	// New chats, which have no conversation yet, look their account's media up directly.
	if mf := c.accountDMMedia("slack", account); mf != nil {
		t.Fatalf("a new chat of the disconnected account offers another account's media: %+v", mf)
	}
	if mf := c.accountDMMedia("slack", otherAccount); mf == nil || mf.Kinds["image"] == nil {
		t.Fatalf("a new chat of the connected account lost its media: %+v", mf)
	}

	f, err := c.features(conv)
	must(err)
	if f.UnavailableReason == "" || f.Send {
		t.Fatalf("a chat of a disconnected account can be sent to: %+v", f)
	}
	if f.Media != nil {
		t.Fatalf("the chat offers another account's media: %+v", f.Media)
	}
	msg := callErr(c, "channel.send_location", map[string]any{"conversation_id": conv, "lat": 45.4, "lng": -75.7})
	if !strings.Contains(msg, "does not take locations") {
		t.Fatalf("a location in the disconnected account's chat returned %q", msg)
	}
	if n, err := c.Store.CountMessages(ctx, conv); err != nil || n != 0 {
		t.Fatalf("the refused location left %d messages: %v", n, err)
	}

	// The connected account's own chat that has no room yet still gets its account's 1:1 media.
	otherRoom := localmx.RoomIDFor("slack", networkid.PortalKey{ID: "fixture-dm", Receiver: "fixture-other"})
	otherConv, _, err := c.Store.EnsureConversation(ctx, otherRoom.String(), otherAccount, "dm")
	must(err)
	f, err = c.features(otherConv)
	must(err)
	if f.Media == nil || f.Media.Kinds["image"] == nil || !f.Media.Location {
		t.Fatalf("the connected account's own chat lost its media: %+v", f.Media)
	}
}
