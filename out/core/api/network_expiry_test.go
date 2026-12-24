//go:build !no_telegram

package api

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	telegram "go.mau.fi/mautrix-telegram/pkg/connector"
	"go.mau.fi/util/jsontime"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"

	"most/core/localmx"
	"most/core/networks"
	"most/core/store"
)

type expiryTestClient struct {
	blockingTestClient
	changes []*bridgev2.MatrixDisappearingTimer
}

func (*expiryTestClient) GetCapabilities(context.Context, *bridgev2.Portal) *event.RoomFeatures {
	return &event.RoomFeatures{DisappearingTimer: &event.DisappearingTimerCapability{
		Types: []event.DisappearingType{event.DisappearingTypeAfterSend}, Timers: []jsontime.Milliseconds{jsontime.MS(24 * time.Hour)},
	}}
}

func (c *expiryTestClient) HandleMatrixDisappearingTimer(_ context.Context, request *bridgev2.MatrixDisappearingTimer) (bool, error) {
	c.changes = append(c.changes, request)
	if c.err != nil {
		return false, c.err
	}
	request.Portal.Disappear = database.DisappearingSettingFromEvent(request.Content)
	return true, nil
}

func TestNativeExpiryConfirmsExactTelegramDM(t *testing.T) {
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
	client, other := &expiryTestClient{}, &expiryTestClient{}
	addLogin := func(loginID networkid.UserLoginID, client *expiryTestClient) string {
		t.Helper()
		_, err := owner.NewLogin(ctx, &database.UserLogin{ID: loginID, Metadata: &telegram.UserLoginMetadata{}}, &bridgev2.NewLoginParams{
			LoadUserLogin: func(_ context.Context, login *bridgev2.UserLogin) error {
				login.Client = client
				return nil
			},
		})
		must(err)
		account := localmx.AccountID("telegram", loginID)
		must(c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: "telegram", BridgeID: "telegram", LoginID: string(loginID), State: "CONNECTED"}))
		return account
	}
	account := addLogin("100", client)
	otherAccount := addLogin("300", other)
	_, err = h.br.GetGhostByID(ctx, "200")
	must(err)
	_, err = c.Store.DB.ExecContext(ctx, `UPDATE ghost SET name_set = true WHERE bridge_id = 'telegram' AND id = '200'`)
	must(err)
	// Reuse the connector's cached ghost after projecting the fixture's authenticated name.
	ghost, err := h.br.GetExistingGhostByID(ctx, "200")
	must(err)
	ghost.NameSet = true
	key := networkid.PortalKey{ID: "user:200", Receiver: "100"}
	room := localmx.RoomIDFor("telegram", key)
	must(h.br.DB.Portal.Insert(ctx, &database.Portal{BridgeID: h.br.ID, PortalKey: key, MXID: room, OtherUserID: "200", RoomType: database.RoomTypeDM}))
	conversation, _, err := c.Store.EnsureConversation(ctx, room.String(), account, "dm")
	must(err)
	params := func(a, scope string, duration int64) map[string]any {
		return map[string]any{"conversation_id": conversation, "account_id": a, "profile_id": scope, "duration_ms": duration}
	}
	for _, invalid := range []map[string]any{
		params(otherAccount, store.GlobalProfile, 86_400_000), params(account, store.EverythingProfile, 86_400_000), params(account, store.GlobalProfile, 1),
	} {
		if callErr(c, "conversation.set_network_expiry", invalid) == "" {
			t.Fatal("unsafe expiry request accepted")
		}
	}
	if callErr(c, "conversation.set_message_expiry", params(account, store.GlobalProfile, 86_400_000)) == "" || len(client.changes)+len(other.changes) != 0 {
		t.Fatal("retired or ineligible request reached a provider")
	}
	client.err = errors.New("fixture provider refusal")
	if callErr(c, "conversation.set_network_expiry", params(account, store.GlobalProfile, 86_400_000)) != errNetworkExpiryUnconfirmed.Error() {
		t.Fatal("provider refusal did not fail closed")
	}
	if portal, err := h.br.DB.Portal.GetByKey(ctx, key); err != nil || portal.Disappear.Timer != 0 {
		t.Fatalf("failure changed timer: %+v, %v", portal, err)
	}
	client.err = nil
	var result NetworkMessageExpiry
	must(json.Unmarshal(call(t, c, "conversation.set_network_expiry", params(account, store.GlobalProfile, 86_400_000)), &result))
	if len(client.changes) != 2 || len(other.changes) != 0 || client.changes[1].Portal.PortalKey != key ||
		client.changes[1].Content.Type != event.DisappearingTypeAfterSend || result.DurationMS != 86_400_000 {
		t.Fatalf("exact native expiry changed incorrectly: %+v", result)
	}
	var state ChatState
	must(json.Unmarshal(call(t, c, "conversation.chat_state", params(account, store.GlobalProfile, 0)), &state))
	if state.NetworkExpiry == nil || state.NetworkExpiry.DurationMS != result.DurationMS || state.Disappearing == nil || state.Disappearing.TimerMS != result.DurationMS {
		t.Fatalf("confirmed timer not projected: %+v", state)
	}
	call(t, c, "conversation.set_network_expiry", params(account, store.GlobalProfile, 86_400_000))
	if len(client.changes) != 2 {
		t.Fatal("unchanged expiry made another provider call")
	}
	call(t, c, "conversation.set_network_expiry", params(account, store.GlobalProfile, 0))
	if len(client.changes) != 3 || client.changes[2].Content.Type != event.DisappearingTypeNone {
		t.Fatal("Off did not change the exact network timer")
	}
}

func TestTelegramExpiryRequiresCanonicalDistinctReceiver(t *testing.T) {
	for _, id := range []networkid.PortalID{"user:", "user:+2", "user:02", "user:2:9", "user:1", "chat:2", "channel:2:9", "user"} {
		if telegramExpiryPeer(networkid.PortalKey{ID: id, Receiver: "1"}) != "" {
			t.Fatalf("invalid peer admitted: %q", id)
		}
	}
	if telegramExpiryPeer(networkid.PortalKey{ID: "user:2"}) != "" ||
		telegramExpiryPeer(networkid.PortalKey{ID: "user:2", Receiver: "1"}) != "2" {
		t.Fatal("split receiving account was not enforced")
	}
}
