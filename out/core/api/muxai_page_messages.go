package api

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"most/core/store"
	"most/core/toolbroker"
)

const (
	muxAIPageRecentLimit      = 8
	muxAIPageMessageBodyLimit = 384
	muxAIPageRecentByteLimit  = 6 << 10
)

type muxAIPageMessage struct {
	ChatID      string `json:"chat_id"`
	MessageID   string `json:"message_id"`
	SentAt      int64  `json:"sent_at_ms"`
	Sender      string `json:"sender,omitempty"`
	FromMe      bool   `json:"from_me,omitempty"`
	Text        string `json:"text"`
	IsTruncated bool   `json:"text_truncated,omitempty"`
}

// muxAIPageRecentMessages projects the exact visible rows named by a foreground Send. It uses
// the same folded/undeleted item view as chat search and the message tool's privacy projection.
func (c *Core) muxAIPageRecentMessages(ctx context.Context, members *store.Membership, profile string, page muxAIPageReference) ([]json.RawMessage, string, error) {
	if !c.appVisible() {
		return nil, "", errMuxAIPageUnavailable
	}
	items, err := c.reads.SearchTimelineItems(ctx, page.RecentMessageIDs, store.TimelineQuery{
		Limit: muxAIPageRecentLimit, ArchiveProfile: profile,
	})
	if err != nil {
		return nil, "", err
	}
	type route struct {
		conversation *store.Conversation
		identity     string
	}
	routes := make(map[int64]route)
	var excerpts []json.RawMessage
	var fingerprints []string
	bytes := 2 // enclosing JSON array
	for _, item := range slices.Backward(items) {
		chat := item.ConversationID
		if chat != page.ConversationID && !slices.Contains(page.ConversationIDs, chat) {
			continue
		}
		source, found := routes[chat]
		if !found {
			cv, err := c.reads.GetConversation(ctx, chat)
			if err != nil {
				return nil, "", err
			}
			identity, err := muxAIInstructionConversationIdentity(ctx, c.reads, members, profile, cv)
			if err != nil {
				return nil, "", err
			}
			source = route{conversation: cv, identity: identity}
			routes[chat] = source
		}
		if source.identity == "" || !muxAIPlainPageMessage(source.conversation, item) {
			continue
		}
		// The folded summary is the current timeline text. The original payload may still contain
		// pre-edit text and must not override the rendered version.
		shown := *item
		shown.Payload = nil
		record, ok := c.itemRecord(ctx, source.conversation, &shown, profile)
		if !ok || strings.TrimSpace(record.Body) == "" {
			continue
		}
		text, truncated := clip(record.Body, muxAIPageMessageBodyLimit)
		name, _ := clip(record.Sender.Name, 80)
		projected, err := json.Marshal(muxAIPageMessage{
			ChatID: record.ConversationID, MessageID: record.ItemID, SentAt: record.Time,
			Sender: name, FromMe: record.Sender.Self, Text: text, IsTruncated: truncated || record.BodyTruncated,
		})
		if err != nil {
			return nil, "", err
		}
		if bytes+len(projected)+1 > muxAIPageRecentByteLimit {
			break
		}
		bytes += len(projected) + 1
		excerpts = append(excerpts, projected)
		fingerprints = append(fingerprints, followupSourceFingerprint(source.identity, item.NativeID))
	}
	// A subsequent model call must still authorize the same exact excerpts. Changed or deleted
	// content cannot remain as old quoted text in the ongoing turn.
	projected, err := json.Marshal(excerpts)
	return excerpts, followupSourceFingerprint(strings.Join(fingerprints, "."), string(projected)), err
}

func muxAIPlainPageMessage(cv *store.Conversation, item *store.Item) bool {
	if chatDomain(cv) != toolbroker.ScopeChats || !muxAILinkItemMatches(cv, item, "message") ||
		item.ArchiveReadOnly || item.BlobRef != "" || item.Live != nil || item.Poll != nil ||
		!slices.Contains([]string{"", "sent", "delivered", "read"}, item.SendStatus) {
		return false
	}
	var payload struct {
		Type string `json:"msgtype"`
	}
	return json.Unmarshal(item.Payload, &payload) == nil &&
		slices.Contains([]string{"", "m.text", "m.notice"}, payload.Type)
}
