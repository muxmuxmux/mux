package api

import (
	"context"
	"encoding/json"

	"most/core/store"
)

type analyzerTriggerReview struct {
	TriggerID, TriggerRevision, ScopeGeneration int64
	AnalyzerRunID                               int64 `json:",omitempty"`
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
	accepted := store.AnalyzerTriggerAcceptance{Sequence: p.Sequence, TriggerID: t.ID, TriggerRevision: t.Revision,
		RunID: proposal.AnalyzerRunID, Proposal: chosen.Result, Source: proposal.Source}
	now := c.now().UnixMilli()
	adjusted := false
	switch proposal.Result.Decision {
	case "update":
		if proposal.Result.NextAction == "" {
			return nil, store.ErrInboxFollowupRevision
		}
		params := inboxFollowupParams{NextAction: &proposal.Result.NextAction, Content: proposal.Result.Content}
		if err := c.applyFollowupFields(ctx, members, p.Profile, &f, params, now); err != nil {
			return nil, err
		}
	case "adjust_trigger":
		if err := applyAnalyzerTriggerDelta(&t, proposal.Result, now); err != nil {
			return nil, err
		}
		if err := c.validateFollowupTrigger(ctx, p.Profile, &t); err != nil {
			return nil, err
		}
		adjusted = true
	default:
		return nil, store.ErrInboxFollowupRevision
	}

	c.mu.Lock()
	if c.settings.Incognito {
		c.mu.Unlock()
		return nil, store.ErrInboxFollowupRevision
	}
	if adjusted {
		_, err = c.Store.AcceptAnalyzerFollowupTrigger(ctx, p.Profile, f.ID, f.Revision, now, t, accepted)
	} else {
		f, err = c.Store.AcceptAnalyzerFollowupUpdate(ctx, p.Profile, f, now, accepted)
	}
	c.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if adjusted {
		c.publishFollowupChanged(p.Profile, p.ID, p.Expected+1)
		c.publishNextTimer()
	} else {
		c.publishFollowupChanged(p.Profile, f.ID, f.Revision)
	}
	c.publish(map[string]any{"type": "analyzer.changed", "profile_id": p.Profile})
	if adjusted {
		f, err = c.getScopedFollowup(ctx, p.Profile, p.ID)
		if err != nil {
			return nil, err
		}
	}
	view, err := c.followupView(ctx, members, p.Profile, f, true)
	if err != nil {
		return nil, err
	}
	return view, c.checkCompareProfile(ctx, p.Profile)
}
