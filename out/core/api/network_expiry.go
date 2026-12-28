package api

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"most/core/localmx"
	"most/core/store"
)

var errNetworkExpiryUnavailable = errors.New("expiry for everyone is unavailable in this chat")
var errNetworkExpiryUnconfirmed = errors.New("the network did not confirm the new expiry timer")

// Subset of the pinned Telegram connector's presets, including Off.
var telegramExpiryOptions = []int64{0, 86_400_000, 604_800_000, 2_678_400_000}

type NetworkMessageExpiry struct {
	DurationMS int64   `json:"duration_ms"`
	OptionsMS  []int64 `json:"options_ms"`
}

type messageExpiryParams struct {
	ConversationID int64  `json:"conversation_id"`
	AccountID      string `json:"account_id"`
	ProfileID      string `json:"profile_id"`
	DurationMS     *int64 `json:"duration_ms"`
}

// The pinned Telegram parser assumes a delimiter. Only accept exact user portals here.
func telegramExpiryPeer(key networkid.PortalKey) networkid.UserID {
	if key.Receiver == "" {
		return ""
	}
	text, ok := strings.CutPrefix(string(key.ID), "user:")
	number, err := strconv.ParseInt(text, 10, 64)
	if !ok || err != nil || number <= 0 || strconv.FormatInt(number, 10) != text || text == string(key.Receiver) {
		return ""
	}
	return networkid.UserID(text)
}

func (c *Core) networkExpiryRoom(ctx context.Context, conv *store.Conversation, profile string) (*chatRoom, error) {
	if conv == nil || conv.Network != "telegram" || conv.Kind != "dm" || conv.ArchiveReadOnly || conv.Request {
		return nil, errNetworkExpiryUnavailable
	}
	bridgeID, key, valid := localmx.ParseRoomID(id.RoomID(conv.NativeID))
	loginID := localmx.LoginOfAccount(bridgeID, conv.AccountID)
	peer := telegramExpiryPeer(key)
	if !valid || bridgeID != conv.Network || peer == "" || key.Receiver != loginID ||
		localmx.RoomIDFor(bridgeID, key) != id.RoomID(conv.NativeID) {
		return nil, errNetworkExpiryUnavailable
	}
	if err := c.checkCompareProfile(ctx, profile); err != nil {
		return nil, err
	}
	if err := c.chatSendAccess(conv, profile); err != nil {
		return nil, err
	}
	accounts, all, err := c.reads.ProfileAccounts(ctx, profile)
	if err != nil || (!all && !accounts[conv.AccountID]) {
		return nil, errNetworkExpiryUnavailable
	}
	room, err := c.directBridgeRoute(conv)
	if err != nil || room.portal.PortalKey != key || room.portal.OtherUserID != peer ||
		room.portal.RoomType != database.RoomTypeDM || room.h.br.Config.PortalEventBuffer != 0 {
		return nil, errNetworkExpiryUnavailable
	}
	if _, ok := room.login.Client.(bridgev2.DisappearTimerChangingNetworkAPI); !ok {
		return nil, errNetworkExpiryUnavailable
	}
	if !telegramExpiryLogin(room.login) {
		return nil, errNetworkExpiryUnavailable
	}
	account, err := c.reads.GetAccount(ctx, conv.AccountID)
	if err != nil || account == nil || account.BridgeID != bridgeID || account.Network != bridgeID ||
		account.LoginID != string(loginID) || account.State != "CONNECTED" || account.LoggedOutLocally() {
		return nil, errNetworkExpiryUnavailable
	}
	ghost, err := room.h.br.GetExistingGhostByID(ctx, peer)
	if err != nil || ghost == nil || !ghost.NameSet || ghost.IsBot {
		return nil, errNetworkExpiryUnavailable
	}
	return room, nil
}

// Bridgev2 saves the portal after an acknowledged native write and when Telegram reports a timer
// change. Read that durable value, not the menu selection or the obsolete local expiry policy.
func networkExpiryOf(ctx context.Context, room *chatRoom) (*NetworkMessageExpiry, error) {
	portal, err := room.h.br.DB.Portal.GetByKey(ctx, room.portal.PortalKey)
	if err != nil || portal == nil || portal.MXID != room.roomID || portal.RoomType != database.RoomTypeDM {
		return nil, errNetworkExpiryUnavailable
	}
	expiry := portal.Disappear.Normalize()
	if expiry.Timer < 0 || (expiry.Timer > 0 && expiry.Type != event.DisappearingTypeAfterSend) {
		return nil, errNetworkExpiryUnavailable
	}
	return &NetworkMessageExpiry{DurationMS: expiry.Timer.Milliseconds(), OptionsMS: telegramExpiryOptions}, nil
}

func (c *Core) setNetworkMessageExpiry(params json.RawMessage) (*NetworkMessageExpiry, error) {
	p, err := parse[messageExpiryParams](params)
	if err != nil {
		return nil, err
	}
	if p.DurationMS == nil || !slices.Contains(telegramExpiryOptions, *p.DurationMS) {
		return nil, errors.New("unsupported network expiry duration")
	}
	if !c.networkExpiryMu.TryLock() {
		return nil, errors.New("another expiry change is in progress")
	}
	defer c.networkExpiryMu.Unlock()
	conv, err := c.reads.GetConversation(c.ctx, p.ConversationID)
	if err != nil || conv == nil || conv.AccountID != p.AccountID {
		return nil, errNetworkExpiryUnavailable
	}
	room, err := c.networkExpiryRoom(c.ctx, conv, p.ProfileID)
	if err != nil {
		return nil, err
	}
	current, err := networkExpiryOf(c.ctx, room)
	if err != nil || current.DurationMS == *p.DurationMS {
		return current, err
	}
	result := room.h.br.QueueMatrixEvent(c.ctx, localmx.DisappearingTimerEvent(room.roomID, time.Duration(*p.DurationMS)*time.Millisecond))
	if result.Queued || !result.Success || result.Ignored || result.Error != nil {
		return nil, errNetworkExpiryUnconfirmed
	}
	confirmed, err := networkExpiryOf(c.ctx, room)
	if err != nil || confirmed.DurationMS != *p.DurationMS {
		return nil, errNetworkExpiryUnconfirmed
	}
	(*sink)(c).ConversationChanged(c.ctx, conv.ID)
	return confirmed, nil
}
