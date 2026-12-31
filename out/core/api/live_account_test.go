//go:build !no_telegram

package api

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	telegram "go.mau.fi/mautrix-telegram/pkg/connector"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"

	"most/core/localmx"
	"most/core/networks"
	"most/core/store"
)

type liveAccountTestClient struct{ bridgev2.NetworkAPI }

func (*liveAccountTestClient) IsLoggedIn() bool                                  { return true }
func (*liveAccountTestClient) Disconnect()                                       {}
func (*liveAccountTestClient) IsThisUser(context.Context, networkid.UserID) bool { return false }
func (*liveAccountTestClient) GetCapabilities(context.Context, *bridgev2.Portal) *event.RoomFeatures {
	return &event.RoomFeatures{}
}

// A chat whose own account is not connected never shares, or stops a share, through another
// account of the network that is (location-sharing.md "Sending"). Fictional accounts and points.
func TestLiveShareNeverUsesAnotherAccount(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	network, err := networks.Get("telegram")
	must(err)
	c.mu.Lock()
	c.settings.Telegram.APIID, c.settings.Telegram.APIHash = 1, "fictional-api-hash"
	c.bridges["telegram"] = &bridgeHandle{net: network}
	c.mu.Unlock()
	must(c.startBridge("telegram"))
	h, err := c.bridge("telegram")
	must(err)
	owner, err := h.br.GetUserByMXID(ctx, localmx.OwnerMXID)
	must(err)
	// Only the other account is connected; the chat's own account has no login.
	_, err = owner.NewLogin(ctx, &database.UserLogin{ID: "300", Metadata: &telegram.UserLoginMetadata{}}, &bridgev2.NewLoginParams{
		LoadUserLogin: func(_ context.Context, login *bridgev2.UserLogin) error {
			login.Client = &liveAccountTestClient{}
			return nil
		},
	})
	must(err)
	account, otherAccount := localmx.AccountID("telegram", "100"), localmx.AccountID("telegram", "300")
	for id, login := range map[string]string{account: "100", otherAccount: "300"} {
		must(c.Store.UpsertAccount(ctx, &store.Account{ID: id, Kind: "chat", Network: "telegram", BridgeID: "telegram", LoginID: login}))
	}
	key := networkid.PortalKey{ID: "user:200", Receiver: "100"}
	room := localmx.RoomIDFor("telegram", key)
	must(h.br.DB.Portal.Insert(ctx, &database.Portal{BridgeID: h.br.ID, PortalKey: key, MXID: room, OtherUserID: "200", RoomType: database.RoomTypeDM}))
	conversation, _, err := c.Store.EnsureConversation(ctx, room.String(), account, "dm")
	must(err)

	var mu sync.Mutex
	var used []networkid.UserLoginID
	record := func(login *bridgev2.UserLogin) {
		mu.Lock()
		defer mu.Unlock()
		used = append(used, login.ID)
	}
	c.liveLoc.senderOf = func(string) *networks.LiveSender {
		return &networks.LiveSender{
			UntilStopped: true,
			Start: func(_ context.Context, login *bridgev2.UserLogin, _ networkid.PortalKey, _, _ float64, _ time.Duration) (networkid.MessageID, error) {
				record(login)
				return "1", nil
			},
			Update: func(_ context.Context, login *bridgev2.UserLogin, _ networkid.PortalKey, _ networkid.MessageID, _, _ float64) error {
				record(login)
				return nil
			},
			Stop: func(_ context.Context, login *bridgev2.UserLogin, _ networkid.PortalKey, _ networkid.MessageID) error {
				record(login)
				return nil
			},
		}
	}

	if info, err := c.startLiveShare(conversation, store.EverythingProfile, account, 45.0, -75.0, time.Hour); err == nil {
		t.Fatalf("a share started without the chat's own account: %+v", info)
	}
	if len(c.listLiveShares()) != 0 {
		t.Fatal("a refused share is listed as running")
	}

	if login := c.liveLoginFor("telegram", account); login != nil {
		t.Fatalf("the disconnected account resolved to login %q", login.ID)
	}
	if login := c.liveLoginFor("telegram", otherAccount); login == nil || login.ID != "300" {
		t.Fatalf("the connected account's own login is not found: %+v", login)
	}
	// A share the chat's account left recorded waits for that account; no other account stops it.
	rec, _ := json.Marshal(liveShareRecord{Network: "telegram", AccountID: account, PortalID: string(key.ID),
		Receiver: string(key.Receiver), Msg: "7", ConversationID: conversation})
	must(c.Store.SetPref(ctx, liveShareScope, "live-old", string(rec)))
	oldPoll, oldGive := liveLeftoverPoll, liveLeftoverGiveUp
	liveLeftoverPoll, liveLeftoverGiveUp = 5*time.Millisecond, 30*time.Millisecond
	defer func() { liveLeftoverPoll, liveLeftoverGiveUp = oldPoll, oldGive }()
	c.stopLeftoverLiveShares(c.leftoverLiveShares())
	if left := c.leftoverLiveShares(); len(left) != 1 {
		t.Fatalf("the leftover share's record did not wait for its account: %v", left)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(used) != 0 {
		t.Fatalf("another account's login carried the share: %v", used)
	}
}
