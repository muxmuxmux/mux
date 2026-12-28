package api

import (
	"context"
	"encoding/json"
	"time"

	"most/core/store"
)

const (
	muxAIFreshnessAge     = int64(90 * 24 * time.Hour / time.Millisecond)
	muxAIFreshnessRecency = int64(7 * 24 * time.Hour / time.Millisecond)
)

type muxAIFreshnessInstruction struct {
	ID       int64 `json:"id"`
	Revision int64 `json:"revision"`
}

type muxAIFreshnessMatter struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

type muxAIFreshnessReview struct {
	Instructions []muxAIFreshnessInstruction `json:"instructions"`
	Matters      []muxAIFreshnessMatter      `json:"matters"`
}

func personalInstructionNeedsReview(row store.PersonalInstruction, o store.PersonalInstructionObservation, now int64) bool {
	return row.Enabled && (row.Source != "" || row.Contains != "") &&
		o.FirstEvaluation > 0 && o.FirstEvaluation <= o.LastEvaluation && o.LastEvaluation <= now &&
		o.LastMatch <= o.LastEvaluation && now-o.LastEvaluation <= muxAIFreshnessRecency &&
		now-max(o.FirstEvaluation, o.LastMatch) >= muxAIFreshnessAge
}

func matterHasRecordedOrigin(row store.InboxFollowup) bool {
	if len(row.Sources) == 0 && len(row.Links) == 0 {
		return false
	}
	for _, source := range row.Sources {
		if source.AccountID == "" || source.ChatNativeID == "" || (source.ItemID != 0 && source.ItemNativeID == "") {
			return false
		}
	}
	return true
}

func (c *Core) handleMuxAIFreshness(ctx context.Context, raw json.RawMessage) (any, error) {
	p, err := parse[struct {
		Profile string `json:"profile_id"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if p.Profile == "" || c.receiptPolicy().Incognito {
		return nil, store.ErrPersonalInstructionProfile
	}
	if err := c.checkCompareProfile(ctx, p.Profile); err != nil {
		return nil, err
	}
	out := muxAIFreshnessReview{
		Instructions: []muxAIFreshnessInstruction{},
		Matters:      []muxAIFreshnessMatter{},
	}
	now := c.now().UnixMilli()
	instructions, observations, err := c.reads.PersonalInstructionsWithFreshness(ctx, p.Profile)
	if err != nil {
		return nil, err
	}
	for _, row := range instructions {
		if personalInstructionNeedsReview(row, observations[row.ID], now) {
			out.Instructions = append(out.Instructions, muxAIFreshnessInstruction{ID: row.ID, Revision: row.Revision})
		}
	}
	matters, err := c.reads.MatterFreshnessCandidates(ctx, p.Profile, now-muxAIFreshnessAge, 24)
	if err != nil {
		return nil, err
	}
	if len(matters) > 0 {
		members, err := c.reads.LoadMembership(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range matters {
			if !matterHasRecordedOrigin(row) {
				continue
			}
			visible, err := c.followupModelVisible(ctx, members, p.Profile, row)
			if err != nil {
				return nil, err
			}
			if !visible {
				continue
			}
			out.Matters = append(out.Matters, muxAIFreshnessMatter{ID: row.ID, Title: row.Title})
			if len(out.Matters) == 8 {
				break
			}
		}
	}
	if c.receiptPolicy().Incognito {
		return nil, store.ErrPersonalInstructionProfile
	}
	return out, c.checkCompareProfile(ctx, p.Profile)
}
