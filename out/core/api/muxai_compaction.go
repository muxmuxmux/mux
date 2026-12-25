package api

import (
	"context"
	"encoding/json"

	"most/core/muxai"
)

func (c *Core) muxAICompactionSummary(ctx context.Context, raw json.RawMessage) (*string, error) {
	p, err := parse[struct {
		ID string `json:"id"`
	}](raw)
	if err != nil || p.ID == "" {
		return nil, err
	}
	id, _, err := c.Store.ConversationIDByNativeID(ctx, muxai.ConversationNativeID)
	if err != nil || id <= 0 {
		return nil, err
	}
	history := muxai.History{Store: c.Store, ConvID: id}
	return history.CompactionSummary(ctx, p.ID)
}
