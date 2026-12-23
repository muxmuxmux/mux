package api

import (
	"encoding/hex"
	"errors"
	"strings"

	"maunium.net/go/mautrix/id"

	"most/core/localmx"
	"most/core/store"
)

type composerAttempt struct {
	ClientSendID      string `json:"client_send_id"`
	ExpectedAccountID string `json:"expected_account_id"`
}

type composerRejected struct{ error }

func (a composerAttempt) eventID(conv *store.Conversation) (id.EventID, error) {
	if len(a.ClientSendID) != 32 || a.ClientSendID != strings.ToLower(a.ClientSendID) {
		return "", composerRejected{errors.New("invalid chat submission identifier")}
	}
	if _, err := hex.DecodeString(a.ClientSendID); err != nil {
		return "", composerRejected{errors.New("invalid chat submission identifier")}
	}
	if conv == nil || a.ExpectedAccountID == "" || conv.AccountID != a.ExpectedAccountID ||
		conv.Request || conv.ArchiveReadOnly || !exactBridgeChat(conv, id.RoomID(conv.NativeID)) {
		return "", composerRejected{errors.New("the selected chat route changed")}
	}
	return id.EventID("$composer-" + a.ClientSendID + ":" + localmx.ServerName), nil
}

func (c *Core) sendComposerAttemptText(convID int64, profileID, text, replyTo, openedAccount string,
	attempt composerAttempt,
) (*store.Item, error) {
	if strings.TrimSpace(text) == "" {
		return nil, composerRejected{errors.New("empty message")}
	}
	conv, err := c.Store.GetConversation(c.ctx, convID)
	if err != nil {
		return nil, composerRejected{err}
	}
	native, err := attempt.eventID(conv)
	if err != nil {
		return nil, err
	}
	profileID = chatSendProfile(profileID)
	if err = c.composerChatAccess(conv, profileID, openedAccount); err != nil {
		return nil, composerRejected{err}
	}
	if err = c.checkChatReply(conv, replyTo); err != nil {
		return nil, composerRejected{err}
	}
	evt := localmx.TextEvent(id.RoomID(conv.NativeID), text, id.EventID(replyTo))
	evt.ID = native
	// The composer has cleared only its submitted draft. A later draft can already exist.
	return c.sendExactBridgeEvent(conv, profileID, evt)
}
