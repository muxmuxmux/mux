package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"most/core/outbound"
	"most/core/sources/bitchat"
	"most/core/store"
)

func personMultiBitchatTextError(text string) error {
	if strings.TrimSpace(text) == "" || !utf8.ValidString(text) {
		return errors.New("Enter valid text to message this Bitchat device")
	}
	if len(text) > bitchat.MaxPrivateContent {
		return fmt.Errorf("Bitchat accepts up to %d UTF-8 bytes in Select multiple. Shorten the message or deselect Bitchat",
			bitchat.MaxPrivateContent)
	}
	return nil
}

func (c *Core) personMultiBitchatLane(ctx context.Context, personID int64, conv *store.Conversation) (*store.BroadcastRecipient, store.PersonMultiSendRoute, error) {
	empty := store.PersonMultiSendRoute{}
	if !bitchatConversation(conv) || conv.Kind != "dm" || conv.Request || conv.ArchiveReadOnly ||
		conv.ThreadKind != "person" || conv.ThreadPersonID == nil || *conv.ThreadPersonID != personID {
		return nil, empty, nil
	}
	in := bitchat.Inbox{AccountID: conv.AccountID}
	peer, ok := in.PeerOfConversation(conv.NativeID)
	if !ok || in.DMConversationID(peer) != conv.NativeID || bitchat.AccountID(peer) == conv.AccountID {
		return nil, empty, nil
	}
	var identity int64
	var label string
	err := c.Store.DB.QueryRowContext(ctx, `
		SELECT i.id, i.display_name FROM most_conversation_identity ci
		JOIN most_identity i ON i.id = ci.identity_id
		JOIN most_person_identity pi ON pi.identity_id = i.id
		WHERE ci.conversation_id = ? AND i.network = ? AND i.native_id = ? AND pi.person_id = ?
		AND (SELECT COUNT(*) FROM most_conversation_identity WHERE conversation_id = ci.conversation_id) = 1
		AND (SELECT COUNT(*) FROM most_person_identity WHERE identity_id = i.id) = 1`,
		conv.ID, bitchat.Network, peer.String(), personID).Scan(&identity, &label)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, empty, nil
	}
	if err != nil {
		return nil, empty, err
	}
	return c.personMultiExistingRoute(ctx, personID, conv, strconv.FormatInt(identity, 10), label)
}

func (c *Core) readyPersonMultiBitchat(ctx context.Context, conv *store.Conversation, lane *store.BroadcastRecipient) error {
	if !bitchatConversation(conv) || lane == nil || lane.PersonID == nil || !lane.PersonMultiSend ||
		lane.ConversationID != conv.ID || lane.FrozenAccountID != conv.AccountID || lane.FrozenConversationNativeID != conv.NativeID {
		return errPersonMultiSendUnavailable
	}
	fresh, _, err := c.personMultiBitchatLane(ctx, *lane.PersonID, conv)
	if err != nil {
		return err
	}
	if fresh == nil || fresh.ThreadKey != lane.ThreadKey {
		return errPersonMultiSendUnavailable
	}
	node, in := c.bitchatNode()
	if node == nil || in == nil || in.AccountID != conv.AccountID {
		return outbound.ErrOffline
	}
	return nil
}

func (c *Core) sendPersonMultiBitchat(ctx context.Context, conv *store.Conversation, lane *store.BroadcastRecipient, payload *store.PersonMultiSendPayload) error {
	if lane == nil || lane.ID == 0 || store.BlastRecipientInContext(ctx) != lane.ID {
		return errPersonMultiSendUnavailable
	}
	if err := personMultiBitchatTextError(lane.Text); err != nil {
		return err
	}
	if payload != nil && payload.Attachment != nil {
		return errors.New("Bitchat supports plain text in Select multiple")
	}
	c.bitchat.life.Lock()
	defer c.bitchat.life.Unlock()
	if err := c.readyPersonMultiBitchat(ctx, conv, lane); err != nil {
		return err
	}
	node, in := c.bitchatNode()
	peer, ok := in.PeerOfConversation(conv.NativeID)
	if !ok {
		return errPersonMultiSendUnavailable
	}
	send := store.WithChatSend(ctx, store.ChatSendRoute{
		ProfileID: lane.ProfileID, NativeID: conv.NativeID, Network: conv.Network, TargetKey: peer.String(),
	})
	id, created := bitchat.NewMessageID(nil), c.now()
	item, err := in.Outgoing(send, conv.ID, id, lane.Text, created, "pending")
	if err != nil {
		return err
	}
	node.RestoreCheckedOutbox(peer, id, lane.Text, created, 0, c.personMultiBitchatPermit(in.AccountID, item.NativeID))
	(*sink)(c).ConversationChanged(ctx, conv.ID)
	return nil
}

// Read the current reviewed lane again immediately before the radio sends its pending text.
func (c *Core) personMultiBitchatPermit(accountID, nativeID string) func() (bool, error) {
	return func() (bool, error) {
		ctx, cancel := context.WithTimeout(c.ctx, time.Second)
		defer cancel()
		lane, err := c.Store.CurrentPersonMultiSendLane(ctx, nativeID)
		if err != nil {
			return false, err
		}
		if lane == nil || lane.Network != bitchat.Network || lane.FrozenAccountID != accountID {
			return false, nil
		}
		err = c.validateQueuedPersonMultiSend(ctx, lane)
		if errors.Is(err, outbound.ErrRouteUnavailable) {
			return false, nil
		}
		return err == nil, err
	}
}
