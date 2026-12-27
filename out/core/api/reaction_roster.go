package api

import (
	"context"
	"encoding/json"
	"errors"

	"most/core/store"
)

func (c *Core) channelReactions(ctx context.Context, raw json.RawMessage) ([]store.ReactionRoster, error) {
	p, err := parse[struct {
		ConversationID int64   `json:"conversation_id"`
		ProfileID      string  `json:"profile_id"`
		ItemIDs        []int64 `json:"item_ids"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if len(p.ItemIDs) == 0 || len(p.ItemIDs) > 200 {
		return nil, errors.New("Invalid message selection")
	}
	conv, err := c.reads.ConversationLite(ctx, p.ConversationID)
	if err != nil {
		return nil, err
	}
	if conv == nil || conv.ArchiveReadOnly || conv.Kind == store.KindStoryFeed {
		return []store.ReactionRoster{}, nil
	}
	profile := c.archiveReadProfile(ctx, p.ProfileID)
	if profile != store.EverythingProfile {
		membership, err := c.reads.LoadMembership(ctx)
		if err != nil {
			return nil, err
		}
		if !membership.In(conv, profile) || membership.Excluded(store.ThreadIDOf(conv), profile) {
			return nil, errors.New("This conversation is outside the active profile")
		}
	}
	return c.reads.MessageReactions(ctx, conv, p.ItemIDs)
}
