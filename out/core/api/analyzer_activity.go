package api

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"most/core/otp"
	"most/core/store"
)

type analyzerActivityView struct {
	Waiting      *analyzerActivityWaiting `json:"waiting,omitempty"`
	Entries      []analyzerActivityEntry  `json:"entries"`
	Running      bool                     `json:"running"`
	CanRunNow    bool                     `json:"can_run_now"`
	StatusReason string                   `json:"status_reason"`
}

type analyzerActivityWaiting struct {
	Reason         string `json:"reason"`
	Pending        int    `json:"pending"`
	NextEligibleTS int64  `json:"next_eligible_ts"`
}

type analyzerActivityEntry struct {
	ID              int64                      `json:"id"`
	RunID           int64                      `json:"run_id,omitempty"`
	TS              int64                      `json:"ts"`
	Phase           string                     `json:"phase"`
	Reason          string                     `json:"reason"`
	Model           string                     `json:"model,omitempty"`
	Provider        string                     `json:"provider,omitempty"`
	ModelInvoked    bool                       `json:"model_invoked"`
	FollowupID      int64                      `json:"followup_id,omitempty"`
	FollowupTitle   string                     `json:"followup_title,omitempty"`
	PromptAvailable bool                       `json:"prompt_available,omitempty"`
	EvalAvailable   bool                       `json:"eval_available,omitempty"`
	AuditedInput    bool                       `json:"audited_input,omitempty"`
	NoSourceInput   bool                       `json:"no_source_input,omitempty"`
	Evidence        []analyzerActivityEvidence `json:"evidence"`
}

type analyzerActivityEvidence struct {
	inboxFollowupEvidence
	Preview string `json:"preview,omitempty"`
}

func (c *Core) readAnalyzerActivity(ctx context.Context, profile string) (analyzerActivityView, error) {
	return c.readAnalyzerActivityWithPreview(ctx, profile, false)
}

func (c *Core) readAnalyzerActivityWithPreview(ctx context.Context, profile string, previewSources bool) (analyzerActivityView, error) {
	empty := analyzerActivityView{Entries: []analyzerActivityEntry{}}
	if c.receiptPolicy().Incognito {
		return empty, nil
	}
	scope, err := c.reads.AnalyzerScope(ctx, profile)
	if err != nil {
		return empty, err
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return empty, err
	}
	history, err := c.reads.AnalyzerActivity(ctx, profile)
	if err != nil {
		return empty, err
	}
	q, err := c.reads.AnalyzerQueue(ctx, profile)
	if err != nil {
		return empty, err
	}
	const maxSources = 80
	checked := make(map[store.AnalyzerRef]inboxFollowupEvidence)
	previews := make(map[store.AnalyzerRef]string)
	evidence := func(ref store.AnalyzerRef) (inboxFollowupEvidence, error) {
		if ev, ok := checked[ref]; ok {
			return ev, nil
		}
		var ev inboxFollowupEvidence
		if len(checked) >= maxSources {
			return ev, nil
		}
		checked[ref] = ev
		it, err := analyzerCurrentItem(ctx, c.reads, profile, members, ref)
		if err != nil || it == nil {
			return ev, err
		}
		ev, err = c.followupEvidence(ctx, members, profile, store.InboxFollowupSource{ConversationID: ref.ConversationID, ItemID: ref.ItemID}, false)
		if errors.Is(err, errInboxFollowupSource) {
			return inboxFollowupEvidence{}, nil
		}
		if err != nil {
			return inboxFollowupEvidence{}, err
		}
		checked[ref] = ev
		if previewSources && ev.Link != "" && otp.Score(otp.Input{Text: it.Summary, SenderName: it.SenderName}) == nil {
			text := it.Summary
			if event, ok := eventPayload(it); it.Kind == "event" && ok {
				text = analyzerEventExcerpt(it, event, c.location())
			}
			runes := []rune(text)
			previews[ref] = string(runes[:min(len(runes), analyzerActivityPreviewLimit+1)])
		}
		return ev, nil
	}
	out := empty
	running := c.analyzerWorking.Load()
	out.Running = running != nil && running.profile == profile
	out.StatusReason = "queue_empty"
	manualReason := c.analyzerHostReasonFor(true)
	if !scope.Enabled {
		manualReason = "disabled"
	}
	if manualReason != "eligible" {
		out.StatusReason = manualReason
	}
	pending := 0
	for _, ref := range q.Refs {
		ev, err := evidence(ref)
		if err != nil {
			return empty, err
		}
		if ev.Link != "" {
			pending++
		}
	}
	if pending > 0 {
		now := c.now().In(c.location())
		w := analyzerActivityWaiting{Reason: c.analyzerHostReason(), Pending: pending,
			NextEligibleTS: q.NextWindowTS}
		if !scope.Enabled {
			w.Reason = "disabled"
			w.NextEligibleTS = 0
		}
		calls, err := c.reads.AnalyzerCalls(ctx, profile, now.Format(time.DateOnly))
		if err != nil {
			return empty, err
		}
		out.CanRunNow = manualReason == "eligible" && calls < 8 && running == nil
		if scope.Enabled && calls >= 8 {
			w.Reason = "daily_budget"
			w.NextEligibleTS = 0
		} else if w.Reason == "eligible" {
			switch {
			case w.NextEligibleTS > now.UnixMilli():
				w.Reason = "debouncing"
			default:
				w.Reason = "ready"
			}
		}
		out.Waiting = &w
	}
	for i := len(history) - 1; i >= 0; i-- {
		record := history[i]
		row := analyzerActivityEntry{ID: record.ID, RunID: record.RunID, TS: record.TS, Phase: record.Phase, Reason: record.Reason, ModelInvoked: record.ModelInvoked, PromptAvailable: record.Prompt != nil && record.Prompt.ScopeGeneration == scope.Generation, Evidence: []analyzerActivityEvidence{}}
		row.EvalAvailable = row.PromptAvailable && record.Phase == "model_started" && record.Prompt.Template == analyzerUnboundTemplate
		row.NoSourceInput = row.PromptAvailable && targetedAnalyzerActivityAudit(record) && len(record.Refs) == 0 && len(record.Prompt.Candidates) == 0
		if record.Phase == "model_started" && (record.Provider != "" || record.Model == string(AnalyzerModelGranite33)) {
			row.Model, row.Provider = analyzerDisplayLabel(record.Model), analyzerDisplayLabel(record.Provider)
		}
		if record.FollowupID > 0 {
			if target, err := c.getScopedFollowup(ctx, profile, record.FollowupID); err == nil {
				row.FollowupID = target.ID
				row.FollowupTitle = target.Title
			} else if row.Phase == "applied" {
				row.Reason = "accepted"
			}
		}
		var refs []analyzerActivityInputRef
		if previewSources && row.PromptAvailable {
			refs, row.AuditedInput = analyzerActivityInputRefs(record)
		}
		if !row.AuditedInput {
			for _, ref := range record.Refs {
				refs = append(refs, analyzerActivityInputRef{ref: ref})
			}
		}
		for _, ref := range refs {
			ev, err := evidence(ref.ref)
			if err != nil {
				return empty, err
			}
			if ev.Link != "" {
				source := analyzerActivityEvidence{inboxFollowupEvidence: ev}
				if row.AuditedInput {
					source.Preview = analyzerActivityExcerpt(previews[ref.ref], ref.excerptRunes)
				}
				row.Evidence = append(row.Evidence, source)
			}
		}
		if len(row.Evidence) > 0 || row.FollowupID > 0 || record.Phase == "cancelled" && len(record.Refs) == 0 && record.FollowupID == 0 {
			out.Entries = append(out.Entries, row)
		}
	}
	latest, err := c.reads.AnalyzerScope(ctx, profile)
	if err != nil {
		return empty, err
	}
	if latest.Generation != scope.Generation || c.receiptPolicy().Incognito {
		return empty, nil
	}
	return out, nil
}

const analyzerActivityPreviewLimit = 240

type analyzerActivityInputRef struct {
	ref          store.AnalyzerRef
	excerptRunes int
}

func targetedAnalyzerActivityAudit(record store.AnalyzerActivity) bool {
	audit := record.Prompt
	return record.Phase == "model_started" && audit != nil && audit.Template == analyzerTriggerTemplate &&
		audit.TargetID > 0 && audit.TargetID == record.FollowupID && audit.TargetRevision > 0
}

// The audit gives the sent rows in order, including the exact evidence of a targeted arrival.
// Legacy audits may have source references without a record of which excerpts were dispatched.
func analyzerActivityInputRefs(record store.AnalyzerActivity) ([]analyzerActivityInputRef, bool) {
	audit := record.Prompt
	if record.Phase != "model_started" || audit == nil || len(audit.Candidates) == 0 {
		return nil, false
	}
	if audit.Template == analyzerTriggerTemplate {
		if !targetedAnalyzerActivityAudit(record) || len(record.Refs) != 1 || len(audit.Candidates) != 1 {
			return nil, false
		}
		ref, candidate := record.Refs[0], audit.Candidates[0]
		if ref.ItemID <= 0 || ref.ConversationID <= 0 || ref.Fingerprint == "" || candidate.Ref != ref.ItemID ||
			candidate.ExcerptRunes < 0 || candidate.ExcerptRunes > analyzerTriggerEvidenceRunes {
			return nil, false
		}
		return []analyzerActivityInputRef{{ref: ref, excerptRunes: candidate.ExcerptRunes}}, true
	}
	if audit.Template != analyzerUnboundTemplate && !analyzerTrackingPromptVersion(audit.Template) {
		return nil, false
	}
	originals := make(map[int64]store.AnalyzerRef, len(record.Refs))
	for _, ref := range record.Refs {
		originals[ref.ItemID] = ref
	}
	refs := make([]analyzerActivityInputRef, 0, len(audit.Candidates))
	for _, candidate := range audit.Candidates {
		if ref, ok := originals[candidate.Ref]; ok {
			refs = append(refs, analyzerActivityInputRef{ref: ref, excerptRunes: candidate.ExcerptRunes})
			delete(originals, candidate.Ref)
		}
	}
	return refs, true
}

func analyzerActivityExcerpt(text string, auditedRunes int) string {
	if auditedRunes <= 0 {
		return ""
	}
	runes := []rune(text)
	shown := min(len(runes), auditedRunes, analyzerActivityPreviewLimit)
	preview := strings.Join(strings.Fields(string(runes[:shown])), " ")
	if preview != "" && shown < len(runes) {
		preview += "…"
	}
	return preview
}

type analyzerPromptView struct {
	Available         bool                           `json:"available"`
	Template          string                         `json:"template,omitempty"`
	Omitted           int                            `json:"omitted_summary_count,omitempty"`
	FollowupID        int64                          `json:"followup_id,omitempty"`
	SummaryIDs        []int64                        `json:"summary_ids"`
	Evidence          []inboxFollowupEvidence        `json:"evidence"`
	Summaries         []store.InboxFollowupCandidate `json:"summaries,omitempty"`
	RenderedSummaries string                         `json:"rendered_summaries,omitempty"`
}

func (c *Core) readAnalyzerPrompt(ctx context.Context, profile string, activityID int64) (analyzerPromptView, error) {
	empty := analyzerPromptView{SummaryIDs: []int64{}, Evidence: []inboxFollowupEvidence{}}
	if activityID <= 0 || c.receiptPolicy().Incognito {
		return empty, nil
	}
	history, err := c.reads.AnalyzerActivity(ctx, profile)
	if err != nil {
		return empty, err
	}
	scope, err := c.reads.AnalyzerScope(ctx, profile)
	if err != nil {
		return empty, err
	}
	for _, record := range history {
		if record.ID != activityID || record.Prompt == nil || record.Prompt.ScopeGeneration != scope.Generation ||
			record.Prompt.Template != analyzerUnboundTemplate && record.Prompt.Template != analyzerTriggerTemplate && !analyzerTrackingPromptVersion(record.Prompt.Template) {
			continue
		}
		members, err := c.reads.LoadMembership(ctx)
		if err != nil {
			return empty, err
		}
		visible, err := c.loadAnalyzerSummaries(ctx, profile)
		if err != nil {
			return empty, err
		}
		allowed := analyzerCandidateIDs(visible)
		for _, id := range record.Prompt.SummaryIDs {
			if !slices.Contains(allowed, id) {
				return empty, nil
			}
		}
		out := empty
		for _, ref := range record.Refs {
			item, err := analyzerCurrentItem(ctx, c.reads, profile, members, ref)
			if item == nil || err != nil {
				return empty, err
			}
			ev, err := c.followupEvidence(ctx, members, profile, store.InboxFollowupSource{
				ConversationID: ref.ConversationID, ItemID: ref.ItemID,
			}, false)
			if errors.Is(err, errInboxFollowupSource) {
				return empty, nil
			}
			if err != nil || ev.Link == "" {
				return empty, err
			}
			out.Evidence = append(out.Evidence, ev)
		}
		current, err := c.reads.AnalyzerScope(ctx, profile)
		if err != nil || current.Generation != scope.Generation || c.receiptPolicy().Incognito {
			return empty, err
		}
		if err := c.checkCompareProfile(ctx, profile); err != nil {
			return empty, err
		}
		rendered, err := renderAnalyzerPrompt(record.Prompt.Template, "", nil)
		if err != nil {
			return empty, err
		}
		out.Template = strings.TrimSuffix(rendered, "\n")
		if record.Prompt.Template == analyzerTriggerTemplate {
			f, err := c.getScopedFollowup(ctx, profile, record.Prompt.TargetID)
			if err != nil || f.Revision != record.Prompt.TargetRevision {
				return empty, err
			}
			out.FollowupID = f.ID
		}
		out.SummaryIDs = append(out.SummaryIDs, record.Prompt.SummaryIDs...)
		out.Omitted = record.Prompt.Omitted
		out.Summaries = record.Prompt.Summaries
		if record.Prompt.SummariesIncluded || len(record.Prompt.Summaries) > 0 {
			out.RenderedSummaries, err = renderAnalyzerSummarySnapshot(record.Prompt.Summaries)
			if err != nil {
				return empty, err
			}
		}
		out.Available = true
		return out, nil
	}
	return empty, nil
}
