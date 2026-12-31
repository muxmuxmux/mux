package api

import (
	"context"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/localmx"
	"most/core/networks"
	"most/core/store"
)

// messagesTypingClient is a connected login whose connector takes typing notifications.
type messagesTypingClient struct {
	mentionTestClient
	typed chan bool
}

func (c messagesTypingClient) HandleMatrixTyping(_ context.Context, msg *bridgev2.MatrixTyping) error {
	select {
	case c.typed <- msg.IsTyping:
	default:
	}
	return nil
}

// channel.typing decides from the chat's privacy and its connector alone. Its answer is the one
// channel.features gives as typing and send_typing, in every state (chat-networks.md "Typing
// indicators"). Fictional accounts and chats.
func TestTypingGoesOutExactlyWhereTheFeaturesSayItDoes(t *testing.T) {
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
	typed := make(chan bool, 4)
	login := func(id networkid.UserLoginID, client bridgev2.NetworkAPI) {
		t.Helper()
		_, err := owner.NewLogin(ctx, &database.UserLogin{ID: id}, &bridgev2.NewLoginParams{
			LoadUserLogin: func(_ context.Context, login *bridgev2.UserLogin) error {
				login.Client = client
				return nil
			},
		})
		must(err)
	}
	login("fixture-typing", messagesTypingClient{typed: typed})
	login("fixture-silent", mentionTestClient{})
	// chat is a conversation of one login, with its bridge room when the login exists. A pending
	// request is one in the room too, as the bridge may resend the room's state at any time.
	chat := func(loginID networkid.UserLoginID, portalID networkid.PortalID, room, request bool) int64 {
		t.Helper()
		account := localmx.AccountID("slack", loginID)
		must(c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: "slack"}))
		key := networkid.PortalKey{ID: portalID, Receiver: loginID}
		roomID := localmx.RoomIDFor("slack", key)
		if room {
			portal, err := h.br.GetPortalByKey(ctx, key)
			must(err)
			portal.MXID, portal.MessageRequest = roomID, request
			must(portal.Save(ctx))
		}
		conv, _, err := c.Store.EnsureConversation(ctx, roomID.String(), account, "dm")
		must(err)
		if request {
			_, err = c.Store.SetConversationRequest(ctx, conv, true)
			must(err)
		}
		return conv
	}
	capable := chat("fixture-typing", "fixture-typing-dm", true, false)
	request := chat("fixture-typing", "fixture-typing-request", true, true)
	silent := chat("fixture-silent", "fixture-silent-dm", true, false)
	offline := chat("fixture-offline", "fixture-offline-dm", false, false)
	must(c.Store.UpsertAccount(ctx, &store.Account{ID: "telegram:fixture", Kind: "chat", Network: "telegram"}))
	imported, _, err := c.Store.EnsureConversation(ctx, "!fixture-imported:most.local", "telegram:fixture", "dm")
	must(err)

	check := func(name string, convID int64, want bool) {
		t.Helper()
		conv, err := c.Store.GetConversation(ctx, convID)
		must(err)
		room, err := c.typingRoom(conv)
		must(err)
		f, err := c.features(convID)
		must(err)
		if got := room != nil; got != want || got != (f.Typing && f.SendTyping) {
			t.Fatalf("%s: typing goes out = %t, want %t; features typing %t, send_typing %t", name, got, want, f.Typing, f.SendTyping)
		}
	}
	check("a connected chat", capable, true)
	check("a pending request", request, false)
	check("a connector without typing", silent, false)
	check("a chat of a disconnected account", offline, false)
	check("a chat with no bridge room", imported, false)

	must(c.typing(capable, true))
	select {
	case started := <-typed:
		if !started {
			t.Fatal("the connector was told typing stopped")
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the connector was not told about typing")
	}

	must(c.setIncognito(true))
	check("a connected chat in Incognito", capable, false)
	must(c.setIncognito(false))
	check("a connected chat after Incognito", capable, true)
}
