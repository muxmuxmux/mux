package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strconv"

	"most/core/devicesync"
	"most/core/store"
)

func (c *Core) personMultiMuxLane(ctx context.Context, personID int64, conv *store.Conversation) (*store.BroadcastRecipient, store.PersonMultiSendRoute, error) {
	peer, ok := c.muxChatPeer(conv)
	if !ok || c.receiptPolicy().Incognito {
		return nil, store.PersonMultiSendRoute{}, nil
	}
	var identity int64
	err := c.Store.DB.QueryRowContext(ctx, `
		SELECT i.id FROM most_conversation_identity ci
		JOIN most_identity i ON i.id = ci.identity_id
		JOIN most_person_identity pi ON pi.identity_id = i.id
		WHERE ci.conversation_id = ? AND i.network = ? AND i.native_id = ? AND pi.person_id = ?
		AND (SELECT COUNT(*) FROM most_conversation_identity WHERE conversation_id = ci.conversation_id) = 1
		AND (SELECT COUNT(*) FROM most_person_identity WHERE identity_id = i.id) = 1`,
		conv.ID, muxChatNetwork, peer.ID, personID).Scan(&identity)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.PersonMultiSendRoute{}, nil
	}
	if err != nil {
		return nil, store.PersonMultiSendRoute{}, err
	}
	return c.personMultiExistingRoute(ctx, personID, conv, strconv.FormatInt(identity, 10), peer.Name)
}

func (c *Core) sendPersonMultiMux(ctx context.Context, conv *store.Conversation, lane *store.BroadcastRecipient, payload *store.PersonMultiSendPayload) error {
	var attachment *devicesync.ChatAttachment
	if payload != nil && payload.Attachment != nil {
		file := payload.Attachment
		if int64(len(payload.Bytes)) != file.Size || (file.Kind != "image" && file.Kind != "file") {
			return errors.New("the saved attachment cannot be sent in this Mux chat")
		}
		hash := sha256.Sum256(payload.Bytes)
		attachment = &devicesync.ChatAttachment{Name: file.Name, Hash: hex.EncodeToString(hash[:]), Data: payload.Bytes}
	}
	_, err := c.queueMuxChatContext(ctx, conv, lane.Text, attachment)
	return err
}
