package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"most/core/otp"
	"most/core/store"
)

func followupMatchRule(t store.InboxFollowupTrigger) followupArrivalRule {
	pattern := func(p *store.InboxFollowupPattern) *followupMatchPattern {
		if p == nil {
			return nil
		}
		return &followupMatchPattern{Kind: p.Kind, Value: p.Value}
	}
	return followupArrivalRule{AccountID: t.AccountID, ConversationID: t.ConversationID, StartsAt: t.StartsAt, ExpiresAt: t.ExpiresAt,
		From: pattern(t.From), To: pattern(t.To), CC: pattern(t.CC), Subject: pattern(t.Subject), Body: pattern(t.Body)}
}

func (c *Core) enqueueFollowupArrival(ctx context.Context, profile string, cv *store.Conversation, item *store.Item, ref store.AnalyzerRef) (bool, error) {
	if _, err := c.activeAnalyzerProfile(ctx, profile); err != nil {
		return false, nil
	}
	rules, err := c.reads.InboxFollowupArrivalTriggers(ctx, profile, cv.AccountID, cv.ID, 32)
	if err != nil {
		return false, err
	}
	matched := false
	for _, rule := range rules {
		if (rule.ConversationNative != "" && rule.ConversationNative != cv.NativeID) ||
			!c.followupTriggerVisible(ctx, profile, rule) || !followupMatchRule(rule).matches(item) {
			continue
		}
		if queued, err := c.enqueueFollowupTrigger(ctx, profile, rule, "item:"+idStr(ref.ItemID)+":"+ref.Fingerprint, item.TS, ref, 0); err != nil {
			return matched, err
		} else {
			matched = matched || queued
		}
	}
	return matched, nil
}

func (c *Core) enqueueFollowupTrigger(ctx context.Context, profile string, trigger store.InboxFollowupTrigger, key string, ts int64, ref store.AnalyzerRef, expectedRevision int64) (bool, error) {
	if c.receiptPolicy().Incognito {
		return false, nil
	}
	f, err := c.getScopedFollowup(ctx, profile, trigger.FollowupID)
	if err != nil {
		return false, err
	}
	if expectedRevision != 0 && f.Revision != expectedRevision {
		return false, store.ErrInboxFollowupRevision
	}
	return c.Store.EnqueueInboxFollowupRun(ctx, store.InboxFollowupRun{
		Profile: profile, FollowupID: f.ID, FollowupRevision: f.Revision, TriggerID: trigger.ID, TriggerRevision: trigger.Revision,
		SourceKey: key, OccurrenceTS: ts, SourceItemID: ref.ItemID, SourceConversationID: ref.ConversationID, SourceFingerprint: ref.Fingerprint,
	})
}

func followupTriggerInWindow(t store.InboxFollowupTrigger, ts int64) bool {
	return t.Enabled && (t.StartsAt == 0 || ts >= t.StartsAt) && (t.ExpiresAt == 0 || ts < t.ExpiresAt)
}

func (c *Core) ownedFollowupAlarm(ctx context.Context, profile string, t store.InboxFollowupTrigger) bool {
	if t.CalendarEventID == 0 {
		return true
	}
	anchor, start, err := c.followupCalendarOccurrence(ctx, profile, t.CalendarEventID)
	return err == nil && anchor == t.CalendarAnchor && start == t.AlarmAt
}

func (c *Core) enqueueDueFollowupTriggers(ctx context.Context, profile string, now int64) error {
	rules, err := c.reads.InboxFollowupDueTriggers(ctx, profile, now, 8)
	if err != nil {
		return err
	}
	for _, rule := range rules {
		if followupTriggerInWindow(rule, rule.AlarmAt) && c.followupTriggerVisible(ctx, profile, rule) && c.ownedFollowupAlarm(ctx, profile, rule) {
			if _, err := c.enqueueFollowupTrigger(ctx, profile, rule, "alarm:"+idStr(rule.AlarmAt), rule.AlarmAt, store.AnalyzerRef{}, 0); err != nil {
				return err
			}
		}
	}
	return nil
}

const analyzerTriggerEvidenceRunes = 500

func (c *Core) runTargetedFollowupOpportunity(ctx context.Context, profile string, engine analyzerLocalEngine) (bool, error) {
	targeted, ok := engine.(interface {
		activityModel(string) string
		proposeFollowupTrigger(context.Context, analyzerTriggerContext) (analyzerTriggerResult, error)
	})
	if !ok || c.receiptPolicy().Incognito {
		return false, nil
	}
	selectedEngine, selected := engine.(analyzerProviderEngine)
	local := !selected || selectedEngine.route.local()
	var provider string
	modelReason := "local_model"
	if selected {
		provider = analyzerDisplayLabel(selectedEngine.route.account.Label)
		if !local {
			modelReason = "selected_provider"
		}
	}
	now := c.now().In(c.location())
	if err := c.enqueueDueFollowupTriggers(ctx, profile, now.UnixMilli()); err != nil {
		return false, err
	}
	token := rand.Text()
	runs, err := c.Store.ClaimInboxFollowupRuns(ctx, profile, token, now.UnixMilli(), now.Add(2*time.Minute).UnixMilli(), 1)
	if err != nil || len(runs) == 0 {
		return false, err
	}
	run := runs[0]
	terminal := false
	defer func() {
		if !terminal {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			defer cancel()
			_, _ = c.Store.FinishInboxFollowupRun(cleanup, profile, run.ID, token, "pending", c.now().UnixMilli())
		}
	}()
	rule, subject, item, valid, err := c.validateTargetedFollowup(ctx, run)
	if err != nil {
		return false, err
	}
	if !valid || !local && item != nil && otp.Score(otp.Input{Text: item.Summary, SenderName: item.SenderName}) != nil {
		terminal, err = c.Store.FinishInboxFollowupRun(ctx, profile, run.ID, token, "terminal", c.now().UnixMilli())
		return false, err
	}
	var refs []store.AnalyzerRef
	if item != nil {
		refs = []store.AnalyzerRef{{ItemID: item.ID, ConversationID: item.ConversationID, Fingerprint: run.SourceFingerprint}}
	}
	batch, err := c.Store.ReserveAnalyzerTriggerSourceBatch(ctx, profile, now, refs)
	if err != nil || batch.ID == 0 {
		return false, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		_ = c.Store.ReleaseAnalyzerBatch(cleanup, batch)
		c.publish(map[string]any{"type": "analyzer.changed", "profile_id": profile})
	}()
	record := func(phase, reason string, invoked bool, prompt *store.AnalyzerPromptAudit) {
		activityCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		entry := store.AnalyzerActivity{TS: c.now().UnixMilli(), Phase: phase, Reason: reason, ModelInvoked: invoked,
			Model: targeted.activityModel(phase), FollowupID: subject.ID, Refs: refs, Prompt: prompt}
		if phase == "model_started" {
			entry.Provider = provider
		}
		if err := c.Store.AppendAnalyzerActivity(activityCtx, batch, entry); err == nil {
			c.publish(map[string]any{"type": "analyzer.changed", "profile_id": profile})
		}
	}
	record("started", "followup_trigger", false, nil)
	if reason := c.analyzerHostReason(); reason != "eligible" {
		record("cancelled", reason, false, nil)
		return true, nil
	}
	input := analyzerTriggerContext{FollowupID: subject.ID, FollowupRevision: subject.Revision, TriggerID: rule.ID,
		TriggerRevision: rule.Revision, OccurrenceTS: run.OccurrenceTS, Kind: rule.Kind, Title: subject.Title, Content: subject.Content, Summary: subject.Summary, NextAction: subject.NextAction}
	var summaries []analyzerSummaryCandidate
	if local {
		input.TriggerConfig, err = json.Marshal(rule)
		if err != nil {
			return true, err
		}
		summaries, err = c.loadAnalyzerSummaries(ctx, profile)
		if err != nil {
			return true, err
		}
	} else {
		input.TriggerConfig = nil
	}
	if item != nil {
		evidence := []rune(item.Summary)
		input.Evidence = string(evidence[:min(analyzerTriggerEvidenceRunes, len(evidence))])
	}
	checkProvider := func() error {
		if !selected {
			return nil
		}
		if err := selectedEngine.checkRoute(ctx, c.reads, profile); err != nil {
			return err
		}
		if _, _, _, valid, err := c.validateTargetedFollowup(ctx, run); err != nil {
			return err
		} else if !valid {
			return analyzerStop("analyzer_access_changed")
		}
		return context.Cause(ctx)
	}
	invoked := false
	modelCtx := context.WithValue(ctx, analyzerPromptContextKey{}, analyzerPromptContext{
		Summaries: summaries,
		OnDispatch: func(template string, fittedSummaries []analyzerSummaryCandidate) error {
			if reason := c.analyzerHostReason(); reason != "eligible" {
				return analyzerStop(reason)
			}
			if err := c.checkAnalyzerDispatch(ctx, batch); err != nil {
				return err
			}
			if err := checkProvider(); err != nil {
				return err
			}
			if selected {
				if err := c.trackAnalyzerSources(ctx, profile, refs); err != nil {
					return err
				}
			}
			charged, err := c.Store.ChargeAnalyzerCall(ctx, batch, c.now().In(c.location()))
			if err != nil {
				return err
			}
			if !charged {
				return errAnalyzerNoCall
			}
			if err := c.recordAnalyzerOwnerDispatch(ctx, batch, refs); err != nil {
				return err
			}
			invoked = true
			var candidates []store.AnalyzerPromptCandidate
			if item != nil {
				candidates = []store.AnalyzerPromptCandidate{{Ref: item.ID, ExcerptRunes: len([]rune(input.Evidence))}}
			}
			record("model_started", modelReason, true, &store.AnalyzerPromptAudit{Template: template, ScopeGeneration: batch.Generation,
				SummaryIDs: analyzerCandidateIDs(fittedSummaries), Summaries: fittedSummaries, SummariesIncluded: summaries != nil, Omitted: len(summaries) - len(fittedSummaries), TargetID: subject.ID, TargetRevision: subject.Revision, Candidates: candidates})
			return checkProvider()
		},
	})
	result, err := targeted.proposeFollowupTrigger(modelCtx, input)
	if err != nil {
		switch reason, stopped := analyzerCancellationReason(err); {
		case errors.Is(err, errAnalyzerNoCall):
			return true, nil
		case errors.Is(err, errAnalyzerInvalidOutput):
			record("rejected", "invalid_output", invoked, nil)
		case stopped:
			record("cancelled", reason, invoked, nil)
		default:
			record("failed", analyzerFailureReason(err), invoked, nil)
		}
		return true, err
	}
	_, _, _, valid, err = c.validateTargetedFollowup(ctx, run)
	if err != nil {
		return true, err
	}
	activeScope, err := c.reads.AnalyzerScope(ctx, profile)
	if err != nil {
		return true, err
	}
	if !valid || !activeScope.Enabled || activeScope.Generation != batch.Generation {
		record("cancelled", "analyzer_access_changed", true, nil)
		return true, nil
	}
	if reason := c.analyzerHostReason(); reason != "eligible" {
		record("cancelled", reason, true, nil)
		return true, nil
	}
	status, phase := "review", "proposal"
	var preview string
	if result.Decision == "false_positive" {
		status, phase = "complete", "noop"
	}
	if result.Decision == "update" {
		preview = "Next action: " + result.NextAction
		if result.Content != nil {
			preview += "\nContent: " + *result.Content
		}
	}
	if result.Decision == "adjust_trigger" {
		if err := applyAnalyzerTriggerDelta(&rule, result, c.now().UnixMilli()); err != nil {
			record("rejected", "ineligible_decision", true, nil)
			return true, err
		}
		if result.Disable {
			preview = "Disable this trigger."
		} else {
			preview = "Move the alarm to " + time.UnixMilli(result.AlarmAt).In(c.location()).Format(time.RFC3339)
		}
	}
	review := analyzerTriggerReview{TriggerID: rule.ID, TriggerRevision: rule.Revision, ScopeGeneration: batch.Generation, AnalyzerRunID: batch.ID, Result: result}
	if len(refs) > 0 {
		review.Source = &refs[0]
	}
	proposed, err := json.Marshal(review)
	if err != nil {
		return true, err
	}
	entry := store.InboxFollowupEntry{Revision: subject.Revision, TS: c.now().UnixMilli(), Kind: "trigger", Operation: fmt.Sprintf("analyzer-trigger:%d", run.ID),
		Text: preview, Reason: result.Reason, Result: string(proposed), Status: status}
	if result.Decision == "false_positive" {
		entry.Result = result.Decision
	}
	var evidenceLink store.InboxFollowupLink
	if item != nil {
		evidenceLink = store.InboxFollowupLink{Kind: item.Kind, ID: item.ID, ConversationID: item.ConversationID}
	} else if rule.CalendarEventID > 0 {
		evidenceLink = store.InboxFollowupLink{Kind: "event", ID: rule.CalendarEventID}
	}
	if evidenceLink.ID > 0 {
		members, err := c.reads.LoadMembership(ctx)
		if err != nil {
			return true, err
		}
		link, _, err := c.resolveFollowupLink(ctx, members, profile, evidenceLink)
		if err != nil {
			return true, err
		}
		entry.Links = []store.InboxFollowupLink{link}
	}
	c.mu.Lock()
	_, err = c.Store.CompleteAnalyzerInboxFollowupRun(ctx, batch, run.ID, token, c.now().UnixMilli(), entry, func(reader *store.Store) error {
		if c.receiptPolicyLocked().Incognito {
			return analyzerStop("incognito")
		}
		if selected {
			if err := selectedEngine.checkRoute(ctx, reader, profile); err != nil {
				return err
			}
			return recheckAnalyzerSources(ctx, reader, profile, refs)
		}
		return nil
	})
	c.mu.Unlock()
	if err != nil {
		if reason, stopped := analyzerCancellationReason(err); stopped {
			record("cancelled", reason, invoked, nil)
		}
		return true, err
	}
	terminal = true
	record(phase, result.Decision, true, nil)
	c.publish(map[string]any{"type": "followups.changed", "profile_id": profile, "id": subject.ID, "revision": subject.Revision})
	return true, nil
}

func (c *Core) validateTargetedFollowup(ctx context.Context, run store.InboxFollowupRun) (store.InboxFollowupTrigger, store.InboxFollowup, *store.Item, bool, error) {
	var empty store.InboxFollowupTrigger
	var none store.InboxFollowup
	if c.receiptPolicy().Incognito {
		return empty, none, nil, false, nil
	}
	f, err := c.getScopedFollowup(ctx, run.Profile, run.FollowupID)
	if errors.Is(err, store.ErrInboxFollowupMissing) || errors.Is(err, store.ErrInboxFollowupProfile) {
		return empty, none, nil, false, nil
	}
	if err != nil || f.Revision != run.FollowupRevision || f.ClosedTS != 0 {
		return empty, none, nil, false, err
	}
	rule, err := c.reads.InboxFollowupTrigger(ctx, run.Profile, f.ID, run.TriggerID)
	if err != nil || rule.Revision != run.TriggerRevision || !followupTriggerInWindow(rule, run.OccurrenceTS) ||
		rule.ExpiresAt != 0 && c.now().UnixMilli() >= rule.ExpiresAt || !c.followupTriggerVisible(ctx, run.Profile, rule) ||
		(rule.Kind == "alarm" && (!c.ownedFollowupAlarm(ctx, run.Profile, rule) || run.OccurrenceTS != rule.AlarmAt)) {
		return empty, none, nil, false, err
	}
	if rule.Kind != "arrival" {
		return rule, f, nil, true, nil
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return empty, none, nil, false, err
	}
	item, err := analyzerCurrentItem(ctx, c.reads, run.Profile, members, store.AnalyzerRef{ItemID: run.SourceItemID, ConversationID: run.SourceConversationID, Fingerprint: run.SourceFingerprint})
	if err != nil || item == nil || !followupMatchRule(rule).matches(item) {
		return empty, none, nil, false, err
	}
	return rule, f, item, true, nil
}

// loadAnalyzerSummaries is shared by the unbound and targeted Analyzer prompts.
func (c *Core) loadAnalyzerSummaries(ctx context.Context, profile string) ([]analyzerSummaryCandidate, error) {
	candidates, err := c.followupCandidates(ctx, profile)
	if err != nil {
		return nil, err
	}
	out := make([]analyzerSummaryCandidate, 0, len(candidates))
	for _, row := range candidates {
		out = append(out, analyzerSummaryCandidate{ID: row.ID, Title: row.Title, Summary: row.Summary})
	}
	return out, nil
}

func analyzerCandidateIDs(summaries []analyzerSummaryCandidate) []int64 {
	ids := make([]int64, 0, len(summaries))
	for _, row := range summaries {
		if !slices.Contains(ids, row.ID) {
			ids = append(ids, row.ID)
		}
	}
	return ids
}

func (c *Core) nextInboxFollowupAlarm() int64 {
	if c.backgroundAnalyzerEngine() == nil || c.receiptPolicy().Incognito {
		return 0
	}
	profile, err := c.activeAnalyzerProfile(c.ctx, "")
	if err != nil {
		return 0
	}
	scope, err := c.reads.AnalyzerScope(c.ctx, profile)
	if err != nil || !scope.Enabled {
		return 0
	}
	now := c.now().UnixMilli()
	due, err := c.reads.NextInboxFollowupAlarm(c.ctx, profile, now)
	if err != nil || due <= now {
		// Existing wake and visibility opportunities materialize late alarms.
		return 0
	}
	return due
}
