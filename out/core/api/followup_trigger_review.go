package api

import (
	"context"
	"encoding/json"

	"most/core/store"
)

type analyzerTriggerReview struct {
	TriggerID, TriggerRevision, ScopeGeneration int64
	Result                                      analyzerTriggerResult
	Source                                      *store.AnalyzerRef
}

func applyAnalyzerTriggerDelta(t *store.InboxFollowupTrigger, p analyzerTriggerResult, now int64) error {
	if p.Disable && p.AlarmAt == 0 {
		t.Enabled = false
		return nil
	}
	if p.Disable || p.AlarmAt <= now || t.Kind != "alarm" || t.CalendarEventID != 0 ||
		t.StartsAt != 0 && p.AlarmAt < t.StartsAt || t.ExpiresAt != 0 && p.AlarmAt >= t.ExpiresAt {
		return errAnalyzerIneligibleDecision
	}
	t.AlarmAt = p.AlarmAt
	return nil
}

func (c *Core) resolveFollowupTrigger(ctx context.Context, raw json.RawMessage) (any, error) {
	p, err := parse[struct {
		Profile  string `json:"profile_id"`
		ID       int64  `json:"id"`
		Sequence int64  `json:"sequence"`
		Expected int64  `json:"expected_revision"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if p.Profile == "" || p.Sequence <= 0 || p.Expected <= 0 || c.receiptPolicy().Incognito {
		return nil, store.ErrInboxFollowupRevision
	}
	f, err := c.getScopedFollowup(ctx, p.Profile, p.ID)
	if err != nil {
		return nil, err
	}
	if f.Revision != p.Expected || f.ClosedTS != 0 {
		return nil, store.ErrInboxFollowupRevision
	}
	_, entries, err := c.reads.InboxFollowupTimeline(ctx, p.Profile, p.ID, p.Expected, 100)
	if err != nil {
		return nil, err
	}
	var chosen *store.InboxFollowupEntry
	for i := range entries {
		e := &entries[i]
		if e.Sequence == p.Sequence && e.Revision == p.Expected && e.Kind == "trigger" && e.Status == "review" {
			chosen = e
			break
		}
	}
	if chosen == nil {
		return nil, store.ErrInboxFollowupRevision
	}
	var proposal analyzerTriggerReview
	if json.Unmarshal([]byte(chosen.Result), &proposal) != nil {
		return nil, store.ErrInboxFollowupRevision
	}
	// This is an explicit review of an existing proposal. Pausing new inference
	// does not revoke independently revalidated source and Follow-up access.
	if _, err := c.activeAnalyzerProfile(ctx, p.Profile); err != nil {
		return nil, err
	}
	t, err := c.reads.InboxFollowupTrigger(ctx, p.Profile, p.ID, proposal.TriggerID)
	if err != nil {
		return nil, err
	}
	if t.Revision != proposal.TriggerRevision || !c.followupTriggerVisible(ctx, p.Profile, t) {
		return nil, store.ErrInboxFollowupRevision
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return nil, err
	}
	if proposal.Source != nil {
		source, err := analyzerCurrentItem(ctx, c.reads, p.Profile, members, *proposal.Source)
		if err != nil {
			return nil, err
		}
		if source == nil {
			return nil, errInboxFollowupSource
		}
	}
	for _, link := range chosen.Links {
		if _, _, err := c.resolveFollowupLink(ctx, members, p.Profile, link); err != nil {
			return nil, err
		}
	}
	params := inboxFollowupParams{Profile: p.Profile, ID: p.ID, ExpectedRevision: p.Expected}
	switch proposal.Result.Decision {
	case "update":
		if proposal.Result.NextAction == "" {
			return nil, store.ErrInboxFollowupRevision
		}
		params.NextAction = &proposal.Result.NextAction
		params.Content = proposal.Result.Content
		return c.callFollowupTriggerReviewMethod(ctx, "followups.update", params)
	case "adjust_trigger":
		if err := applyAnalyzerTriggerDelta(&t, proposal.Result, c.now().UnixMilli()); err != nil {
			return nil, err
		}
		params.Trigger = &t
		if _, err := c.callFollowupTriggerReviewMethod(ctx, "followups.set_trigger", params); err != nil {
			return nil, err
		}
		return c.callFollowupTriggerReviewMethod(ctx, "followups.get", inboxFollowupParams{Profile: p.Profile, ID: p.ID})
	default:
		return nil, store.ErrInboxFollowupRevision
	}
}

func (c *Core) callFollowupTriggerReviewMethod(ctx context.Context, method string, p inboxFollowupParams) (any, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return c.handleInboxFollowups(ctx, method, raw)
}
