package api

import (
	"encoding/json"
	"errors"
	"fmt"

	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"most/core/localmx"
	"most/core/sources/github"
	"most/core/store"
)

func chatSendProfile(profileID string) string {
	if profileID == "" {
		return store.EverythingProfile
	}
	return profileID
}

func (c *Core) chatSendAccess(conv *store.Conversation, profileID string) error {
	if conv == nil || conv.Kind == store.KindStoryFeed {
		return errors.New("no such conversation")
	}
	if profileID == store.EverythingProfile {
		return nil
	}
	membership, err := c.reads.LoadMembership(c.ctx)
	if err != nil {
		return err
	}
	if !membership.In(conv, profileID) {
		return errors.New("this conversation is outside the active profile")
	}
	return nil
}

func (c *Core) sendDirectText(convID int64, profileID, text, replyTo string, muxAIReadOnly bool) (*store.Item, error) {
	return c.sendComposerText(convID, profileID, text, replyTo, muxAIReadOnly, "")
}

// composerChatAccess lets the open-channel composer address its exact live bridge chat.
func (c *Core) composerChatAccess(conv *store.Conversation, profileID, openedAccountID string) error {
	if openedAccountID != "" {
		if conv == nil || conv.AccountID != openedAccountID {
			return errors.New("the opened chat account changed")
		}
		if conv.ArchiveReadOnly {
			return errors.New("Imported conversation is read-only")
		}
		if !conv.Request && (conv.Kind == "dm" || conv.Kind == "group") && exactBridgeChat(conv, id.RoomID(conv.NativeID)) {
			return nil
		}
	}
	return c.chatSendAccess(conv, profileID)
}

func exactBridgeChat(conv *store.Conversation, roomID id.RoomID) bool {
	bridgeID, key, valid := localmx.ParseRoomID(roomID)
	loginID := localmx.LoginOfAccount(bridgeID, conv.AccountID)
	return valid && roomID == id.RoomID(conv.NativeID) && key.ID != "" && bridgeID == conv.Network &&
		loginID != "" && (key.Receiver == "" || key.Receiver == loginID)
}

func (c *Core) checkChatReply(conv *store.Conversation, nativeID string) error {
	if nativeID == "" {
		return nil
	}
	item, err := c.Store.ItemByNativeID(c.ctx, nativeID)
	if err != nil {
		return err
	}
	if item == nil || item.ConversationID != conv.ID || item.AccountID != conv.AccountID {
		return errors.New("the reply does not belong to the opened chat")
	}
	return nil
}

func (c *Core) sendComposerText(convID int64, profileID, text, replyTo string, muxAIReadOnly bool, openedAccountID string) (*store.Item, error) {
	return c.sendComposerTextOnRoute(convID, profileID, text, replyTo, muxAIReadOnly, openedAccountID, nil)
}

func (c *Core) sendComposerTextOnRoute(convID int64, profileID, text, replyTo string, muxAIReadOnly bool, openedAccountID string, expected *store.Conversation) (*store.Item, error) {
	if text == "" {
		return nil, errors.New("empty message")
	}
	conv, err := c.Store.GetConversation(c.ctx, convID)
	if err != nil {
		return nil, err
	}
	if expected != nil && (conv == nil || conv.NativeID != expected.NativeID || conv.AccountID != expected.AccountID ||
		conv.Network != expected.Network || conv.Request || conv.ArchiveReadOnly) {
		return nil, errors.New("the reviewed chat route changed")
	}
	if muxAIConversation(conv) {
		return c.muxAISubmit(conv, profileID, text, muxAIReadOnly)
	}
	profileID = chatSendProfile(profileID)
	if err = c.composerChatAccess(conv, profileID, openedAccountID); err != nil {
		return nil, err
	}
	var item *store.Item
	switch {
	case muxChatConversation(conv):
		if replyTo != "" {
			return nil, errors.New("quoted replies are unavailable in Mux chats")
		}
		item, err = c.queueMuxChat(conv, text, nil)
	case kdeconnectConversation(conv):
		item, err = c.sendDirectKDEText(conv, profileID, text)
	case bitchatConversation(conv):
		item, err = c.sendDirectBitchat(conv, profileID, text)
	case localsendConversation(conv):
		_, items, sendErr := c.localsendSendToChat(conv.ID, "", "", nil, text, profileID)
		if sendErr != nil {
			return nil, sendErr
		}
		item = items[0]
	case conv.Network == github.Network:
		item, err = c.sendGitHub(store.WithNativeSendProfile(c.ctx, profileID), conv, text, replyTo)
	case conv.Kind == "email_thread":
		acc := c.gmailAccount(conv)
		if acc == nil {
			return nil, errors.New("the original email account is unavailable")
		}
		item, err = acc.Reply(store.WithNativeSendProfile(c.ctx, profileID), conv.ID, text)
	case localmx.LoginOfAccount(conv.Network, conv.AccountID) != "":
		if _, _, valid := localmx.ParseRoomID(id.RoomID(conv.NativeID)); !valid {
			return c.sendText(convID, text, replyTo)
		}
		if openedAccountID != "" {
			if err = c.checkChatReply(conv, replyTo); err != nil {
				return nil, err
			}
		}
		evt := localmx.TextEvent(id.RoomID(conv.NativeID), text, id.EventID(replyTo))
		item, err = c.sendExactBridgeEvent(conv, profileID, evt)
	default:
		return c.sendText(convID, text, replyTo)
	}
	if err == nil {
		c.clearConversationDraft(convID)
	}
	return item, err
}

func (c *Core) sendDirectBridgeEvent(conv *store.Conversation, profileID string, evt *event.Event) (*store.Item, error) {
	profileID = chatSendProfile(profileID)
	if err := c.chatSendAccess(conv, profileID); err != nil {
		return nil, err
	}
	return c.sendExactBridgeEvent(conv, profileID, evt)
}

func (c *Core) sendExactBridgeEvent(conv *store.Conversation, profileID string, evt *event.Event) (*store.Item, error) {
	if !exactBridgeChat(conv, evt.RoomID) {
		return nil, errors.New("this conversation has no exact chat route")
	}
	room, routeErr := c.directBridgeRoute(conv)
	return c.queueExactBridgeEvent(conv, profileID, evt, room, routeErr)
}

func (c *Core) queueExactBridgeEvent(conv *store.Conversation, profileID string, evt *event.Event, room *chatRoom, routeErr error) (*store.Item, error) {
	raw, err := json.Marshal(&evt.Content)
	if err != nil {
		return nil, err
	}
	mapped, _ := localmx.MapEvent(evt.Type.Type, raw, "")
	item := &store.Item{
		AccountID: conv.AccountID, ConversationID: conv.ID, Kind: "message", NativeID: string(evt.ID),
		EventType: evt.Type.Type, FromMe: true, TS: evt.Timestamp, Summary: mapped.Summary, Payload: raw,
		BlobRef: localmx.BlobHash(mapped.MediaURL), SendStatus: "pending",
	}
	if routeErr != nil {
		item.SendStatus, item.SendError = "failed", routeErr.Error()
	}
	ctx := store.WithChatSend(c.ctx, store.ChatSendRoute{ProfileID: profileID, NativeID: conv.NativeID, Network: conv.Network})
	inserted, err := c.Store.InsertItem(ctx, item, false)
	if err != nil {
		return nil, err
	}
	if !inserted {
		return nil, errors.New("the chat send already exists")
	}
	(*sink)(c).ItemAdded(c.ctx, item, false)
	if room != nil {
		c.queueDirectChatEvent(room, evt)
	}
	return c.Store.GetItem(c.ctx, item.ID)
}

var errOriginalChatAccountDisconnected = errors.New("the original account is disconnected")

func (c *Core) directBridgeRoute(conv *store.Conversation) (*chatRoom, error) {
	// The repository's unkeyed group portals may otherwise select another linked login.
	bridgeID, key, valid := localmx.ParseRoomID(id.RoomID(conv.NativeID))
	loginID := localmx.LoginOfAccount(bridgeID, conv.AccountID)
	if !valid || key.ID == "" || bridgeID != conv.Network || loginID == "" || (key.Receiver != "" && key.Receiver != loginID) {
		return nil, errors.New("the original chat route is unavailable")
	}
	room, err := c.chatRoomFor(conv)
	if err != nil {
		return nil, err
	}
	if room.portal == nil || room.portal.MXID != room.roomID || room.login == nil ||
		room.login.ID != loginID || room.login.UserMXID != localmx.OwnerMXID ||
		room.login.Client == nil || !room.login.Client.IsLoggedIn() {
		return nil, errOriginalChatAccountDisconnected
	}
	if room.portal.UserBlocked {
		return nil, errors.New("the original chat is blocked")
	}
	if key.Receiver == "" {
		links, err := room.h.br.DB.UserPortal.GetAllForUserInPortal(c.ctx, localmx.OwnerMXID, key)
		if err != nil {
			return nil, err
		}
		if len(links) != 1 || links[0].LoginID != loginID {
			return nil, errors.New("the original account is unavailable for this chat")
		}
	}
	return room, nil
}

func (c *Core) queueDirectChatEvent(room *chatRoom, evt *event.Event) {
	if res := room.h.br.QueueMatrixEvent(c.ctx, evt); res.Error != nil {
		// A queue error alone cannot establish non-delivery. A definite connector status, if
		// already received, wins over this fallback.
		c.setChatSendStatus(string(evt.ID), "uncertain", "Delivery could not be confirmed")
	}
}

func (c *Core) setChatSendStatus(nativeID, status, detail string) {
	convID, err := c.Store.SetItemSendStatus(c.ctx, nativeID, status, detail)
	if err != nil {
		c.log.Warn().Err(err).Msg("Could not save chat delivery state")
	} else if convID != 0 {
		(*sink)(c).ItemChanged(c.ctx, convID, nativeID)
	}
}

func (c *Core) claimChatSendRetry(item *store.Item, nextNativeID string) (bool, error) {
	claimed, err := c.Store.ClaimChatSendRetry(c.ctx, item, nextNativeID)
	if claimed {
		(*sink)(c).ItemChanged(c.ctx, item.ConversationID, nextNativeID)
	}
	return claimed, err
}

func (c *Core) retryChatSend(convID, itemID int64, profileID string, nativeAttempt int64) (*store.Item, error) {
	return c.retryComposerChatSend(convID, itemID, profileID, nativeAttempt, "")
}

func (c *Core) retryComposerChatSend(convID, itemID int64, profileID string, nativeAttempt int64, openedAccountID string) (*store.Item, error) {
	item, err := c.Store.GetItem(c.ctx, itemID)
	if err != nil {
		return nil, err
	}
	if item == nil || item.ConversationID != convID || !item.FromMe {
		return nil, errors.New("no such chat send")
	}
	conv, err := c.Store.GetConversation(c.ctx, convID)
	if err != nil {
		return nil, err
	}
	profileID = chatSendProfile(profileID)
	var content event.MessageEventContent
	if openedAccountID != "" && (item.Kind != "message" || item.EventType != event.EventMessage.Type ||
		json.Unmarshal(item.Payload, &content) != nil || content.MsgType != event.MsgText) {
		openedAccountID = ""
	}
	if err = c.composerChatAccess(conv, profileID, openedAccountID); err != nil {
		return nil, err
	}
	if item.Kind == "email" || item.Kind == "github" {
		if item.ChatSendProfileID == "" || item.ChatSendProfileID != profileID || conv.AccountID != item.AccountID {
			return nil, errors.New("the original submission is unavailable in this profile")
		}
		if !item.CanRetrySend || nativeAttempt != item.NativeSendAttempt {
			return item, nil
		}
		if item.Kind == "email" {
			if acc := c.gmailByID(item.AccountID); acc != nil && acc.CanSend() {
				return acc.RetrySend(c.ctx, item, profileID)
			}
		} else if acc := c.githubAccount(conv); acc != nil {
			return acc.RetrySend(c.ctx, conv, item, profileID)
		}
		return nil, errors.New("the original account is unavailable")
	}
	if item.Kind != "message" {
		return nil, errors.New("no such chat send")
	}
	route, err := c.Store.ChatSendRoute(c.ctx, itemID)
	if err != nil {
		return nil, err
	}
	if route == nil || route.ProfileID != profileID || route.NativeID != conv.NativeID ||
		route.Network != conv.Network || item.AccountID != conv.AccountID {
		return nil, errors.New("the original chat route is unavailable in this profile")
	}
	if !item.CanRetrySend {
		return item, nil
	}
	if openedAccountID != "" {
		if err = c.checkChatReply(conv, string(content.GetRelatesTo().GetReplyTo())); err != nil {
			return nil, err
		}
	}
	switch {
	case kdeconnectConversation(conv):
		err = c.retryDirectKDESend(conv, item, route.TargetKey)
	case bitchatConversation(conv):
		err = c.retryBitchat(conv, item)
	case localsendConversation(conv):
		err = c.retryLocalSend(conv, item, route.TargetKey)
	default:
		err = c.retryDirectBridgeSend(conv, item)
	}
	if err != nil {
		return nil, err
	}
	return c.Store.GetItem(c.ctx, itemID)
}

func (c *Core) retryDirectBridgeSend(conv *store.Conversation, item *store.Item) error {
	room, err := c.directBridgeRoute(conv)
	if err != nil {
		c.setChatSendStatus(item.NativeID, "failed", err.Error())
		return nil
	}
	var content event.MessageEventContent
	if err = json.Unmarshal(item.Payload, &content); err != nil {
		return fmt.Errorf("the saved chat message could not be read: %w", err)
	}
	if root := content.GetRelatesTo().GetThreadParent(); root != "" {
		if err = c.channelThreadAccess(c.ctx, conv, item.ChatSendProfileID); err != nil {
			return err
		}
		parent, err := c.channelThreadParent(c.ctx, conv, string(root))
		if err != nil {
			return err
		}
		room, err = c.channelThreadSendRoute(c.ctx, conv, parent)
		if err != nil {
			return err
		}
	}
	if item.BlobRef != "" {
		if _, err = c.blobs.PathFor(c.blobs.URI(item.BlobRef)); err != nil {
			c.setChatSendStatus(item.NativeID, "failed", "The saved attachment is unavailable")
			return nil
		}
	}
	evt := localmx.MessageEvent(room.roomID, &content, item.EventType == event.EventSticker.Type)
	claimed, err := c.claimChatSendRetry(item, string(evt.ID))
	if err == nil && claimed {
		c.queueDirectChatEvent(room, evt)
	}
	return err
}
