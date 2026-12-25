package api

import (
	"context"
	"errors"
	"slices"

	"most/core/store"
)

type linkedInboxFollowup struct {
	ID              int64   `json:"id"`
	Revision        int64   `json:"revision"`
	Title           string  `json:"title"`
	NextAction      string  `json:"next_action,omitempty"`
	ActivityTS      int64   `json:"activity_ts"`
	ConversationIDs []int64 `json:"conversation_ids"`
}

func (c *Core) linkedInboxFollowups(ctx context.Context, members *store.Membership, profile string) ([]linkedInboxFollowup, error) {
	result := make([]linkedInboxFollowup, 0)
	if c.receiptPolicy().Incognito {
		return result, nil
	}
	rows, err := c.reads.ActiveInboxFollowupsWithChatConnections(ctx, profile)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		conversations, err := c.inboxFollowupConversationIDs(ctx, members, profile, row)
		if err != nil {
			return nil, err
		}
		if len(conversations) > 0 {
			result = append(result, linkedInboxFollowup{
				ID: row.ID, Revision: row.Revision, Title: row.Title, NextAction: row.NextAction,
				ActivityTS: row.ActivityTS, ConversationIDs: conversations,
			})
		}
	}
	return result, nil
}

func (c *Core) inboxFollowupConversationIDs(ctx context.Context, members *store.Membership, profile string, row store.InboxFollowup) ([]int64, error) {
	var conversations []int64
	for _, source := range row.Sources {
		if slices.Contains(conversations, source.ConversationID) {
			continue
		}
		evidence, err := c.followupEvidence(ctx, members, profile, source, true)
		if errors.Is(err, errInboxFollowupSource) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if evidence.kind != "event" {
			conversations = append(conversations, evidence.ConversationID)
		}
	}
	for _, link := range row.Links {
		if link.Anchor == "" || slices.Contains(conversations, link.ConversationID) {
			continue
		}
		switch link.Kind {
		case "chat", "message", "email":
		default:
			continue
		}
		_, view, err := c.resolveFollowupLink(ctx, members, profile, link)
		if errors.Is(err, errInboxFollowupSource) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !slices.Contains(conversations, view.ConversationID) {
			conversations = append(conversations, view.ConversationID)
		}
	}
	slices.Sort(conversations)
	return conversations, nil
}
