package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"most/core/localmx"
	"most/core/store"

	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

const maxChannelThreadPage = 100

var errChannelThreadRoute = errors.New("This chat doesn't have a native thread route")
var errChannelThreadRoot = errors.New("The original message is unavailable for a thread reply")

type channelThreadInput struct {
	ConversationID int64   `json:"conversation_id"`
	ProfileID      string  `json:"profile_id"`
	Root           string  `json:"root_id"`
	ItemIDs        []int64 `json:"item_ids"`
	Text           string  `json:"text"`
	BeforeTS       int64   `json:"before_ts"`
	BeforeID       int64   `json:"before_id"`
	Limit          int     `json:"limit"`
}

type channelThreadPage struct {
	Parent     *store.Item   `json:"parent,omitempty"`
	Replies    []*store.Item `json:"replies"`
	More       bool          `json:"more"`
	CanSend    bool          `json:"can_send"`
	SendReason string        `json:"send_reason,omitempty"`
}

func channelThreadHistory(conv *store.Conversation) bool {
	if conv == nil || conv.ArchiveReadOnly || conv.Request ||
		(conv.Kind != "dm" && conv.Kind != "group") || !exactBridgeChat(conv, id.RoomID(conv.NativeID)) {
		return false
	}
	switch conv.Network {
	case "slack", "googlechat", "matrix":
		return true
	case "discord", "whatsapp", "messenger":
		return conv.Kind == "group"
	default:
		return false
	}
}

func (c *Core) channelThreadAccess(ctx context.Context, conv *store.Conversation, profileID string) error {
	if !channelThreadHistory(conv) {
		return errChannelThreadRoute
	}
	profileID = chatSendProfile(profileID)
	return c.chatSendAccess(conv, profileID)
}

func (c *Core) handleChannelThread(ctx context.Context, method string, params json.RawMessage) (any, error) {
	p, err := parse[channelThreadInput](params)
	if err != nil {
		return nil, err
	}
	conv, err := c.Store.GetConversation(ctx, p.ConversationID)
	if err != nil {
		return nil, err
	}
	if err = c.channelThreadAccess(ctx, conv, p.ProfileID); err != nil {
		return nil, err
	}
	if method == "channel.thread_counts" {
		if len(p.ItemIDs) > maxChannelThreadPage {
			return nil, errors.New("Too many messages for one thread count request")
		}
		return c.Store.ChannelThreadCounts(ctx, conv, p.ItemIDs)
	}
	if p.Root == "" || len(p.Root) > 512 {
		return nil, errChannelThreadRoot
	}
	if method == "channel.thread_send" {
		return c.sendChannelThread(ctx, conv, p)
	}
	return c.readChannelThread(ctx, conv, p)
}

func (c *Core) readChannelThread(ctx context.Context, conv *store.Conversation, p channelThreadInput) (*channelThreadPage, error) {
	limit := p.Limit
	if limit == 0 {
		limit = 50
	}
	if limit < 1 || limit > maxChannelThreadPage || p.BeforeTS < 0 || p.BeforeID < 0 || (p.BeforeTS == 0 && p.BeforeID != 0) {
		return nil, errors.New("Invalid thread page")
	}
	parent, err := c.channelThreadParent(ctx, conv, p.Root)
	if err != nil {
		return nil, err
	}
	items, err := c.Store.ChannelThreadPage(ctx, conv, p.Root, p.BeforeTS, p.BeforeID, limit+1)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []*store.Item{}
	}
	result := &channelThreadPage{Parent: parent, Replies: items, More: len(items) > limit}
	if result.More {
		result.Replies = items[1:]
	}
	if p.BeforeTS == 0 {
		_, err = c.channelThreadSendRoute(ctx, conv, parent)
		result.CanSend = err == nil
		if err != nil {
			result.SendReason = sentence(err.Error())
		}
	}
	return result, nil
}

func (c *Core) channelThreadParent(ctx context.Context, conv *store.Conversation, root string) (*store.Item, error) {
	items, err := c.Store.ItemsByNativeIDs(ctx, []string{root})
	if err != nil || len(items) == 0 {
		return nil, err
	}
	item := items[0]
	if item.AccountID != conv.AccountID || item.ConversationID != conv.ID ||
		item.Kind != "message" || item.RelationType != "" || item.ChannelThreadRoot != "" {
		return nil, nil
	}
	return item, nil
}

func (c *Core) channelThreadSendRoute(ctx context.Context, conv *store.Conversation, parent *store.Item) (*chatRoom, error) {
	if parent == nil || parent.Redacted || parent.ArchiveReadOnly || parent.EventType != event.EventMessage.Type {
		return nil, errChannelThreadRoot
	}
	switch parent.SendStatus {
	case "pending", "failed", "uncertain":
		return nil, errChannelThreadRoot
	}
	r, err := c.directBridgeRoute(conv)
	if err != nil {
		return nil, err
	}
	caps := r.login.Client.GetCapabilities(ctx, r.portal)
	if caps == nil || !caps.Thread.Partial() {
		return nil, errChannelThreadRoute
	}
	// bridgev2 looks up root IDs globally by bridge and may fall through to a normal send
	// for a missing root. Require the original provider row in the exact portal up front.
	root, err := r.h.br.DB.Message.GetPartByMXID(ctx, id.EventID(parent.NativeID))
	if err != nil {
		return nil, err
	}
	if root == nil || root.ID == "" || root.Room != r.portal.PortalKey || (root.ThreadRoot != "" && root.ThreadRoot != root.ID) {
		return nil, errChannelThreadRoot
	}
	if check := r.h.net.CheckExistingThread; check != nil {
		if err := check(ctx, r.login, r.portal, root); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (c *Core) sendChannelThread(ctx context.Context, conv *store.Conversation, p channelThreadInput) (*store.Item, error) {
	if strings.TrimSpace(p.Text) == "" {
		return nil, errors.New("Empty message")
	}
	parent, err := c.channelThreadParent(ctx, conv, p.Root)
	if err != nil {
		return nil, err
	}
	r, err := c.channelThreadSendRoute(ctx, conv, parent)
	if err != nil {
		return nil, err
	}
	evt := localmx.ThreadTextEvent(r.roomID, p.Text, id.EventID(p.Root))
	return c.queueExactBridgeEvent(conv, chatSendProfile(p.ProfileID), evt, r, nil)
}
