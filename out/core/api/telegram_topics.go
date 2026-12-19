package api

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"most/core/localmx"

	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

type telegramTopic struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

func (c *Core) telegramTopics(ctx context.Context, convID int64, profileID string) ([]telegramTopic, error) {
	topics := []telegramTopic{}
	conv, err := c.Store.GetConversation(ctx, convID)
	if err != nil || conv == nil || conv.ArchiveReadOnly || conv.Request || conv.Kind != "group" ||
		conv.Network != "telegram" || !exactBridgeChat(conv, id.RoomID(conv.NativeID)) {
		return topics, err
	}
	profileID = chatSendProfile(profileID)
	membership, err := c.reads.LoadMembership(ctx)
	if err != nil || !membership.In(conv, profileID) {
		return topics, err
	}
	parents, err := c.Store.StatesOfType(ctx, conv.NativeID, event.StateSpaceParent.Type)
	if err != nil {
		return topics, err
	}
	for _, st := range parents {
		if !isTelegramForumTopic(conv.NativeID, st.StateKey) {
			continue
		}
		var parent event.SpaceParentEventContent
		if json.Unmarshal(st.Content, &parent) != nil || !parent.Canonical || len(parent.Via) == 0 {
			continue
		}
		children, err := c.Store.TelegramForumTopics(ctx, conv.AccountID, st.StateKey)
		if err != nil {
			return topics, err
		}
		for _, child := range children {
			if isTelegramForumTopic(child.NativeID, st.StateKey) && exactBridgeChat(child, id.RoomID(child.NativeID)) &&
				membership.In(child, profileID) {
				topics = append(topics, telegramTopic{ID: child.ID, Title: child.Title})
			}
		}
		break
	}
	return topics, nil
}

// The pinned Telegram bridge represents a forum as channel:<id>:-1 and its topics as
// channel:<id>:<topic id>, with no suffix on the General topic.
func isTelegramForumTopic(room, parent string) bool {
	network, key, ok := localmx.ParseRoomID(id.RoomID(room))
	parentNetwork, parentKey, valid := localmx.ParseRoomID(id.RoomID(parent))
	if !ok || !valid || network != "telegram" || parentNetwork != network || key.Receiver != parentKey.Receiver {
		return false
	}
	forum, found := strings.CutSuffix(string(parentKey.ID), ":-1")
	if !found || !strings.HasPrefix(forum, "channel:") {
		return false
	}
	if string(key.ID) == forum {
		return true
	}
	topic, found := strings.CutPrefix(string(key.ID), forum+":")
	num, err := strconv.ParseInt(topic, 10, 64)
	return found && err == nil && num > 0
}

func (c *Core) handleTelegramTopics(ctx context.Context, params json.RawMessage) (any, error) {
	p, err := parse[struct {
		ConversationID int64  `json:"conversation_id"`
		ProfileID      string `json:"profile_id"`
	}](params)
	if err != nil {
		return nil, err
	}
	return c.telegramTopics(ctx, p.ConversationID, p.ProfileID)
}
