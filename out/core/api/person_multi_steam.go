package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"most/core/outbound"
	"most/core/store"
)

func (c *Core) personMultiSteamLane(ctx context.Context, personID int64, conv *store.Conversation) (*store.BroadcastRecipient, store.PersonMultiSendRoute, error) {
	empty := store.PersonMultiSendRoute{}
	peer, ok := steamPersonMultiPeer(conv)
	if !ok || !c.steamEnabled() {
		return nil, empty, nil
	}
	var identity int64
	err := c.Store.DB.QueryRowContext(ctx, `
		SELECT i.id FROM most_conversation_identity ci
		JOIN most_identity i ON i.id = ci.identity_id
		JOIN most_person_identity pi ON pi.identity_id = i.id
		JOIN most_identity_source src ON src.identity_id = i.id
		WHERE ci.conversation_id = ? AND i.network = 'steam' AND i.native_id = ? AND pi.person_id = ?
		AND src.account_id = ? AND src.origin = 'directory' AND src.relation = 'friend'
		AND (SELECT COUNT(*) FROM most_conversation_identity WHERE conversation_id = ci.conversation_id) = 1
		AND (SELECT COUNT(*) FROM most_person_identity WHERE identity_id = i.id) = 1`,
		conv.ID, peer, personID, conv.AccountID).Scan(&identity)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, empty, nil
	}
	if err != nil {
		return nil, empty, err
	}
	return c.personMultiExistingRoute(ctx, personID, conv, strconv.FormatInt(identity, 10), "")
}

func steamPersonMultiPeer(conv *store.Conversation) (string, bool) {
	if conv == nil || conv.Network != steamNetwork || conv.Kind != "dm" || conv.ArchiveReadOnly || conv.Request {
		return "", false
	}
	peer, ok := strings.CutPrefix(conv.NativeID, conv.AccountID+"/")
	owner, steam := strings.CutPrefix(conv.AccountID, "steam/")
	return peer, ok && steam && steamID(owner) && steamID(peer) && peer != owner
}

func (c *Core) readyPersonMultiSteam(ctx context.Context, conv *store.Conversation) error {
	if _, ok := steamPersonMultiPeer(conv); !ok || !c.steamEnabled() {
		return errPersonMultiSendUnavailable
	}
	account, err := c.Store.GetAccount(ctx, conv.AccountID)
	if err != nil {
		return err
	}
	_, rosterReady := c.steamPresence.Load(conv.AccountID)
	if account == nil || account.State != "CONNECTED" || !rosterReady {
		return outbound.ErrOffline
	}
	return nil
}

func (c *Core) sendPersonMultiSteam(ctx context.Context, conv *store.Conversation, lane *store.BroadcastRecipient, payload *store.PersonMultiSendPayload) error {
	if store.BlastRecipientInContext(ctx) != lane.ID || strings.TrimSpace(lane.Text) == "" ||
		(payload != nil && payload.Attachment != nil) {
		return errors.New("Steam takes a text message in Select multiple")
	}
	if err := c.readyPersonMultiSteam(ctx, conv); err != nil {
		return err
	}
	body, err := json.Marshal(map[string]string{"msgtype": "m.text", "body": lane.Text})
	if err != nil {
		return err
	}
	item := &store.Item{
		AccountID: conv.AccountID, ConversationID: conv.ID, Kind: "message", EventType: "m.room.message",
		NativeID: conv.AccountID + "/multi-pending/" + uuid.NewString(), TS: c.now().UnixMilli(),
		FromMe: true, Summary: lane.Text, Payload: body, SendStatus: "pending",
	}
	added, err := c.Store.InsertItem(ctx, item, false)
	if err != nil {
		return err
	}
	if !added {
		return errors.New("the Steam message is already queued")
	}
	(*sink)(c).ItemAdded(ctx, item, false)
	c.publish(map[string]any{"type": "steam.person_multi_ready", "account_id": conv.AccountID})
	return nil
}

type steamPersonMultiClaim struct {
	Attempt  string `json:"attempt"`
	ClientID string `json:"client_id"`
	Peer     string `json:"peer"`
	Text     string `json:"text"`
}

type steamPersonMultiCompletion struct {
	Attempt   string  `json:"attempt"`
	Peer      string  `json:"peer"`
	Outcome   string  `json:"outcome"`
	Timestamp int64   `json:"timestamp"`
	Ordinal   *uint32 `json:"ordinal"`
}

func (c *Core) claimSteamPersonMultiSend(account string) (*steamPersonMultiClaim, error) {
	ctx := c.ctx
	for i := 0; i < 8; i++ {
		lane, err := c.Store.PendingSteamPersonMultiSend(ctx, account)
		if err != nil || lane == nil {
			return nil, err
		}
		err = c.validateQueuedPersonMultiSend(ctx, lane)
		if errors.Is(err, outbound.ErrRouteUnavailable) {
			conv, err := c.Store.SetItemSendStatus(ctx, lane.ItemNativeID, "failed", "The selected Steam chat is no longer available")
			if err != nil {
				return nil, err
			}
			(*sink)(c).ItemChanged(ctx, conv, lane.ItemNativeID)
			continue
		}
		if err != nil {
			return nil, err
		}
		conv, err := c.Store.GetConversation(ctx, lane.ConversationID)
		if err != nil {
			return nil, err
		}
		if err := c.readyPersonMultiSteam(ctx, conv); err != nil {
			return nil, err
		}
		peer, _ := steamPersonMultiPeer(conv)
		clientID := strings.TrimPrefix(lane.ItemNativeID, account+"/multi-pending/")
		if _, err := uuid.Parse(clientID); err != nil {
			return nil, errPersonMultiSendUnavailable
		}
		claimed, err := c.Store.ClaimSteamPersonMultiSend(ctx, lane)
		if err != nil || !claimed {
			return nil, err
		}
		return &steamPersonMultiClaim{Attempt: lane.ItemNativeID, ClientID: clientID, Peer: peer, Text: lane.Text}, nil
	}
	return nil, nil
}

func (c *Core) completeSteamPersonMultiSend(account string, result steamPersonMultiCompletion) error {
	ctx := c.ctx
	lane, err := c.Store.CurrentPersonMultiSendLane(ctx, result.Attempt)
	if err != nil || lane == nil {
		return err
	}
	if lane.Network != steamNetwork || lane.FrozenAccountID != account ||
		lane.FrozenConversationNativeID != account+"/"+result.Peer || !steamID(result.Peer) {
		return errPersonMultiSendUnavailable
	}
	var receipt, note string
	var ts int64
	switch result.Outcome {
	case "sent":
		if result.Timestamp <= 0 || result.Timestamp > int64(^uint32(0)) || result.Ordinal == nil {
			return errors.New("Steam did not return a usable acknowledgement")
		}
		receipt = lane.FrozenConversationNativeID + "/" + strconv.FormatInt(result.Timestamp, 10) +
			"/" + strconv.FormatUint(uint64(*result.Ordinal), 10)
		ts = time.Unix(result.Timestamp, 0).UnixMilli()
	case "failed":
		note = "The selected Steam friend was unavailable before sending"
	case "uncertain":
		note = "Steam did not confirm the message"
	default:
		return errors.New("invalid Steam attempt result")
	}
	conversation, err := c.Store.CompleteSteamPersonMultiSend(ctx, account, result.Attempt, receipt, result.Outcome, note, ts)
	if err != nil || conversation == 0 {
		return err
	}
	(*sink)(c).ItemChanged(ctx, conversation, result.Attempt)
	if receipt != "" {
		(*sink)(c).ItemChanged(ctx, conversation, receipt)
	}
	c.publish(map[string]any{"type": "broadcasts.changed"})
	return nil
}
