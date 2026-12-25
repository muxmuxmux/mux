package api

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"most/core/otp"
	"most/core/store"
)

// Analyzer engines produce typed review proposals from bounded evidence.
type analyzerLocalEngine interface {
	Propose(context.Context, []analyzerCandidate) ([]analyzerProposal, error)
}

type analyzerCandidate struct {
	Ref       int64                        `json:"ref"`
	Excerpt   string                       `json:"excerpt"`
	Kind      string                       `json:"kind,omitempty"`
	Target    *analyzerTarget              `json:"target,omitempty"`
	Ambiguous bool                         `json:"ambiguous,omitempty"`
	Tracking  *analyzerTrackingObservation `json:"tracking,omitempty"`
}

type analyzerTarget struct {
	ID       int64 `json:"followup_id"`
	Revision int64 `json:"revision"`
}

type analyzerProposal struct {
	Ref        int64                    `json:"ref"`
	Decision   string                   `json:"decision"`
	Title      string                   `json:"title,omitempty"`
	Progress   string                   `json:"progress,omitempty"`
	NextAction string                   `json:"next_action,omitempty"`
	FollowupID int64                    `json:"followup_id,omitempty"`
	Revision   int64                    `json:"revision,omitempty"`
	Tracking   *analyzerTrackingBinding `json:"tracking,omitempty"`
}

func analyzerFingerprint(it *store.Item) string {
	return store.AnalyzerItemFingerprint(it.AccountID, it.NativeID, it.Kind, it.Summary, string(it.Payload))
}

func analyzerChat(cv *store.Conversation) store.AnalyzerChat {
	return store.AnalyzerChat{ID: cv.ID, Account: cv.AccountID, Native: cv.NativeID}
}

func analyzerSourceAllowed(ctx context.Context, reader *store.Store, members *store.Membership, profile string, cv *store.Conversation) (bool, error) {
	if cv == nil || cv.ArchiveReadOnly || cv.Request || cv.Kind == store.KindStoryFeed ||
		cv.Network == MuxAINetwork || !members.In(cv, profile) ||
		(profile != store.EverythingProfile && members.Profile(profile) == nil) {
		return false, nil
	}
	if store.IncognitoEligible(cv) {
		incognito, err := reader.ShowInIncognito(ctx, cv)
		if err != nil || incognito {
			return false, err
		}
	}
	account, err := reader.GetAccount(ctx, cv.AccountID)
	return account != nil && account.Network == cv.Network, err
}

func analyzerInbound(it *store.Item) bool {
	return it != nil && !it.FromMe && !it.Redacted && !it.ArchiveReadOnly && it.RelationType == "" &&
		(it.Kind == "message" || it.Kind == "email" || it.Kind == "event")
}

func (c *Core) enqueueAnalyzerItem(ctx context.Context, it *store.Item, cv *store.Conversation, edit bool) error {
	if cv == nil || !analyzerInbound(it) || it.AccountID != cv.AccountID || c.receiptPolicy().Incognito {
		return nil
	}
	profile, err := c.activeAnalyzerProfile(ctx, "")
	if err != nil {
		return err
	}
	scope, err := c.reads.AnalyzerScope(ctx, profile)
	if err != nil || !scope.Enabled {
		return err
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return err
	}
	allowed, err := analyzerSourceAllowed(ctx, c.reads, members, profile, cv)
	if err != nil || !allowed || !muxAILinkItemMatches(cv, it, it.Kind) {
		return err
	}
	ref := store.AnalyzerRef{ItemID: it.ID, ConversationID: cv.ID, Fingerprint: analyzerFingerprint(it)}
	if profile == store.GlobalProfile {
		if source := verifiedAnalyzerOwnerSource(cv, it); source != "" {
			if err := c.Store.RememberAnalyzerOwnerSource(ctx, it.AccountID, source, ref); err != nil {
				return err
			}
		}
	}
	if err := c.Store.QueueAnalyzerRef(ctx, profile, scope.Generation, ref, c.now().UnixMilli(), edit); err != nil {
		return err
	}
	c.wakeReminderLoop()
	return nil
}

func analyzerCurrentItem(ctx context.Context, reader *store.Store, profile string, members *store.Membership, ref store.AnalyzerRef) (*store.Item, error) {
	cv, err := reader.GetConversation(ctx, ref.ConversationID)
	if err != nil {
		return nil, err
	}
	allowed, err := analyzerSourceAllowed(ctx, reader, members, profile, cv)
	if err != nil || !allowed {
		return nil, err
	}
	it, err := reader.AnalyzerUnredactedItem(ctx, ref.ItemID)
	if err != nil || it == nil {
		return nil, err
	}
	if !analyzerInbound(it) || !muxAILinkItemMatches(cv, it, it.Kind) || analyzerFingerprint(it) != ref.Fingerprint {
		return nil, nil
	}
	return it, nil
}

var (
	errAnalyzerNoCall             = errors.New("Analyzer call slot is no longer available")
	errAnalyzerInvalidOutput      = errors.New("invalid Analyzer output")
	errAnalyzerIneligibleDecision = errors.New("Analyzer decision conflicts with candidate policy")
)

func analyzerRejectionReason(err error) string {
	if errors.Is(err, errAnalyzerIneligibleDecision) {
		return "ineligible_decision"
	}
	return "invalid_output"
}

func validAnalyzerProposalFields(p analyzerProposal) bool {
	if len(p.Title) > 200 || len(p.Progress) > 500 || len(p.NextAction) > 500 || p.NextAction != strings.TrimSpace(p.NextAction) || p.Title != strings.TrimSpace(p.Title) ||
		p.Progress != strings.TrimSpace(p.Progress) {
		return false
	}
	if p.Tracking != nil && p.Decision != "tracking_update" {
		return false
	}
	switch p.Decision {
	case "update":
		return p.FollowupID > 0 && p.Revision > 0 && p.Title == "" && p.Progress != "" && p.NextAction != ""
	case "create", "review":
		return p.FollowupID == 0 && p.Revision == 0 && p.Title != "" && p.NextAction == ""
	case "noop", "tracking_update":
		return p.FollowupID == 0 && p.Revision == 0 && p.Title == "" && p.Progress == "" && p.NextAction == ""
	}
	return false
}

func (c analyzerCandidate) allowedDecisions() []string {
	var decisions []string
	switch {
	case c.Ambiguous:
		decisions = []string{"review", "noop"}
	case c.Target != nil:
		decisions = []string{"update", "review", "noop"}
	default:
		decisions = []string{"create", "review", "noop"}
	}
	if c.Tracking != nil {
		decisions = append(decisions, "tracking_update")
	}
	return decisions
}

func (c analyzerCandidate) permits(p analyzerProposal) bool {
	if p.Tracking != nil || !slices.Contains(c.allowedDecisions(), p.Decision) {
		return false
	}
	return p.Decision != "update" || *c.Target == (analyzerTarget{ID: p.FollowupID, Revision: p.Revision})
}

func validateAnalyzerProposals(input []analyzerCandidate, proposals []analyzerProposal) (map[int64]analyzerProposal, error) {
	out := make(map[int64]analyzerProposal, len(proposals))
	if len(input) != len(proposals) {
		return nil, errAnalyzerInvalidOutput
	}
	for _, p := range proposals {
		idx := slices.IndexFunc(input, func(c analyzerCandidate) bool { return c.Ref == p.Ref })
		if _, duplicate := out[p.Ref]; duplicate || idx < 0 || !validAnalyzerProposalFields(p) {
			return nil, errAnalyzerInvalidOutput
		}
		if !input[idx].permits(p) {
			return nil, errAnalyzerIneligibleDecision
		}
		out[p.Ref] = p
	}
	return out, nil
}

func (c *Core) runAnalyzerOpportunity(ctx context.Context, profile string, engine analyzerLocalEngine) error {
	return c.runAnalyzerBatch(ctx, profile, engine, false)
}

func (c *Core) runAnalyzerBatch(ctx context.Context, profile string, engine analyzerLocalEngine, manual bool) error {
	selectedEngine, selected := engine.(analyzerProviderEngine)
	hostGuard := selected || c.cfg.analyzerEngine != nil
	if engine == nil || c.receiptPolicy().Incognito {
		return nil
	}
	now := c.now().In(c.location())
	nativeEngine, native := engine.(analyzerRuntimeEngine)
	bounded := native || selected
	local := native || selected && selectedEngine.route.local()
	var batch store.AnalyzerBatch
	var err error
	switch {
	case bounded:
		batch, err = c.Store.ReserveBoundedAnalyzerArrival(ctx, profile, now, manual)
	case manual:
		batch, err = c.Store.ReserveManualAnalyzerBatch(ctx, profile, now)
	default:
		batch, err = c.Store.ReserveAnalyzerBatch(ctx, profile, now)
	}
	if err != nil || batch.ID == 0 {
		return err
	}
	modelInvoked := false
	model, provider, modelReason := nativeEngine.activityModel("model_started"), "", "local_model"
	if selected {
		model = selectedEngine.activityModel("model_started")
		provider = analyzerDisplayLabel(selectedEngine.route.account.Label)
		if !local {
			modelReason = "selected_provider"
		}
	}
	recordActivity := func(phase, reason string, refs []store.AnalyzerRef, prompt *store.AnalyzerPromptAudit) {
		activityCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		entry := store.AnalyzerActivity{TS: c.now().UnixMilli(), Phase: phase, Reason: reason, ModelInvoked: modelInvoked, Refs: refs, Prompt: prompt}
		if phase == "model_started" {
			entry.Model, entry.Provider = model, provider
		}
		if err := c.Store.AppendAnalyzerActivity(activityCtx, batch, entry); err == nil {
			c.publish(map[string]any{"type": "analyzer.changed", "profile_id": profile})
		}
	}
	activity := func(phase, reason string, refs []store.AnalyzerRef) {
		recordActivity(phase, reason, refs, nil)
	}
	started := "eligible_window"
	if manual {
		started = "manual_batch"
	}
	activity("started", started, batch.Refs)
	defer func() {
		defer c.publish(map[string]any{"type": "analyzer.changed", "profile_id": profile})
		// Release even if the opportunity was cancelled. If release fails the durable lease expires.
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		if err := c.Store.ReleaseAnalyzerBatch(releaseCtx, batch); err != nil {
			c.log.Warn().Msg("Analyzer lease release failed")
		}
	}()
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return err
	}
	var input []analyzerCandidate
	inputBytes := 2 // JSON array delimiters
	decisions := make([]store.AnalyzerDecision, 0, len(batch.Refs))
	for _, ref := range batch.Refs {
		it, err := analyzerCurrentItem(ctx, c.reads, profile, members, ref)
		if err != nil {
			return err
		}
		if it == nil || strings.TrimSpace(it.Summary) == "" || otp.Score(otp.Input{Text: it.Summary, SenderName: it.SenderName}) != nil {
			decisions = append(decisions, store.AnalyzerDecision{Ref: ref})
			continue
		}
		if bounded && len(input) > 0 {
			continue
		}
		candidate, err := c.buildAnalyzerCandidate(ctx, profile, it)
		if err != nil {
			return err
		}
		candidate.Tracking, _, err = c.analyzerTrackingObservation(ctx, c.reads, members, profile, it)
		if err != nil {
			return err
		}
		encoded, _ := json.Marshal(candidate)
		if inputBytes+len(encoded)+1 > 12000 {
			break
		}
		inputBytes += len(encoded) + 1
		input = append(input, candidate)
		decisions = append(decisions, store.AnalyzerDecision{Ref: ref})
	}
	activity("rules", "deterministic_checks", batch.Refs)
	if len(input) > 0 {
		if hostGuard {
			if reason := c.analyzerHostReasonFor(manual); reason != "eligible" {
				activity("cancelled", reason, batch.Refs)
				return nil
			}
		}
		if err := c.checkAnalyzerDispatch(ctx, batch); err != nil {
			if reason, stopped := analyzerCancellationReason(err); stopped {
				activity("cancelled", reason, batch.Refs)
			}
			return err
		}
		modelCtx, cancel := context.WithTimeout(ctx, time.Minute)
		selectedRefs := make([]store.AnalyzerRef, 0, len(input))
		for _, candidate := range input {
			for _, ref := range batch.Refs {
				if ref.ItemID == candidate.Ref {
					selectedRefs = append(selectedRefs, ref)
					break
				}
			}
		}
		charge := func() error {
			if hostGuard {
				if reason := c.analyzerHostReasonFor(manual); reason != "eligible" {
					return analyzerStop(reason)
				}
			}
			if err := c.checkAnalyzerDispatch(modelCtx, batch); err != nil {
				return err
			}
			if selected {
				if err := selectedEngine.checkRoute(modelCtx, c.reads, profile); err != nil {
					return err
				}
				if err := c.trackAnalyzerSources(modelCtx, profile, selectedRefs); err != nil {
					return err
				}
			}
			charged, err := c.Store.ChargeAnalyzerSourceCall(modelCtx, batch, c.now().In(c.location()), selectedRefs)
			if err != nil {
				return err
			}
			if !charged {
				return errAnalyzerNoCall
			}
			if err := c.recordAnalyzerOwnerDispatch(modelCtx, batch, selectedRefs); err != nil {
				return err
			}
			modelInvoked = true
			return nil
		}
		propose := engine.Propose
		if bounded {
			var summaries []analyzerSummaryCandidate
			if local {
				summaries, err = c.loadAnalyzerSummaries(ctx, profile)
				if err != nil {
					cancel()
					return err
				}
			}
			if native {
				propose = nativeEngine.proposeBoundedArrival
			}
			modelCtx = context.WithValue(modelCtx, analyzerPromptContextKey{}, analyzerPromptContext{
				Summaries: summaries,
				OnArrivalDispatch: func(template string, fittedSummaries []analyzerSummaryCandidate, fitted []analyzerCandidate) error {
					if err := charge(); err != nil {
						return err
					}
					recordActivity("model_started", modelReason, selectedRefs, &store.AnalyzerPromptAudit{
						Template: template, ScopeGeneration: batch.Generation, SummaryIDs: analyzerCandidateIDs(fittedSummaries), Summaries: fittedSummaries,
						SummariesIncluded: summaries != nil, Omitted: len(summaries) - len(fittedSummaries), Candidates: analyzerCandidateAudit(fitted),
					})
					if selected {
						if err := selectedEngine.checkRoute(modelCtx, c.reads, profile); err != nil {
							return err
						}
						return c.recheckAnalyzerSources(modelCtx, profile, selectedRefs)
					}
					return nil
				},
			})
		} else {
			if err := charge(); err != nil {
				cancel()
				if errors.Is(err, errAnalyzerNoCall) {
					return nil
				}
				if reason, stopped := analyzerCancellationReason(err); stopped {
					activity("cancelled", reason, batch.Refs)
				}
				return err
			}
			activity("model_started", "local_model", batch.Refs)
		}
		proposals, err := propose(modelCtx, input)
		if err == nil {
			err = context.Cause(modelCtx)
		}
		cancel()
		if errors.Is(err, errAnalyzerNoCall) {
			return nil
		}
		if err != nil {
			if reason, stopped := analyzerCancellationReason(err); stopped {
				activity("cancelled", reason, batch.Refs)
			} else if errors.Is(err, errAnalyzerInvalidOutput) || errors.Is(err, errAnalyzerIneligibleDecision) {
				activity("rejected", analyzerRejectionReason(err), batch.Refs)
			} else {
				activity("failed", analyzerFailureReason(err), batch.Refs)
			}
			return err
		}
		validated, err := validateAnalyzerProposals(input, proposals)
		if err != nil {
			activity("rejected", analyzerRejectionReason(err), batch.Refs)
			return err
		}
		for i := range decisions {
			p, exists := validated[decisions[i].Ref.ItemID]
			if exists && p.Decision != "noop" {
				if p.Decision == "tracking_update" {
					at := slices.IndexFunc(input, func(candidate analyzerCandidate) bool { return candidate.Ref == p.Ref })
					binding := input[at].Tracking.binding
					p.Tracking = &binding
				}
				raw, _ := json.Marshal(p)
				decisions[i].Proposal = string(raw)
			}
		}
	}
	c.mu.Lock()
	err = c.Store.FinishAnalyzerBatch(ctx, batch, c.now().UnixMilli(), decisions, modelInvoked, func(reader *store.Store, d store.AnalyzerDecision) (bool, error) {
		if c.receiptPolicyLocked().Incognito {
			return false, analyzerStop("incognito")
		}
		if selected {
			if err := selectedEngine.checkRoute(ctx, reader, profile); err != nil {
				return false, err
			}
		}
		if hostGuard {
			if reason := c.analyzerSignalReasonFor(manual, local || !selected); reason != "eligible" {
				return false, analyzerStop(reason)
			}
		}
		prefs, err := reader.Prefs(ctx, "")
		if err != nil {
			return false, err
		}
		if analyzerProfileOf(prefs) != profile {
			return false, store.ErrInboxFollowupProfile
		}
		members, err := reader.LoadMembership(ctx)
		if err != nil {
			return false, err
		}
		item, err := analyzerCurrentItem(ctx, reader, profile, members, d.Ref)
		if err != nil || item == nil {
			return false, err
		}
		if d.Proposal == "" {
			return true, nil
		}
		var p analyzerProposal
		if err := json.Unmarshal([]byte(d.Proposal), &p); err != nil {
			return false, err
		}
		if p.Decision == "tracking_update" {
			evidence, err := c.currentAnalyzerTracking(ctx, reader, members, profile, p, item)
			return evidence != nil, err
		}
		return analyzerTargetCurrent(ctx, reader, profile, p, item)
	})
	c.mu.Unlock()
	if reason, stopped := analyzerCancellationReason(err); stopped {
		activity("cancelled", reason, batch.Refs)
	}
	return err
}

func (c *Core) buildAnalyzerCandidate(ctx context.Context, profile string, it *store.Item) (analyzerCandidate, error) {
	text := []rune(it.Summary)
	candidate := analyzerCandidate{Ref: it.ID, Excerpt: string(text[:min(500, len(text))])}
	if event, ok := eventPayload(it); it.Kind == "event" && ok {
		candidate.Kind = "event"
		candidate.Excerpt = analyzerEventExcerpt(it, event, c.location())
	}
	var err error
	candidate.Target, candidate.Ambiguous, err = findAnalyzerTarget(ctx, c.reads, profile, it)
	return candidate, err
}

func analyzerTargetCurrent(ctx context.Context, reader *store.Store, profile string, p analyzerProposal, item *store.Item) (bool, error) {
	if p.Decision != "create" && p.Decision != "update" {
		return true, nil
	}
	target, ambiguous, err := findAnalyzerTarget(ctx, reader, profile, item)
	return err == nil && (analyzerCandidate{Target: target, Ambiguous: ambiguous}).permits(p), err
}

func findAnalyzerTarget(ctx context.Context, reader *store.Store, profile string, item *store.Item) (*analyzerTarget, bool, error) {
	cv, err := reader.GetConversation(ctx, item.ConversationID)
	if err != nil || cv == nil {
		return nil, true, err
	}
	const limit = 32
	matches, err := reader.AnalyzerLinkedFollowupCandidates(ctx, profile, analyzerChat(cv), limit+1)
	if err != nil || len(matches) > limit {
		return nil, true, err
	}
	replyTo := item.MessageReplyTarget()
	var target *analyzerTarget
	var sameChat bool
	for _, f := range matches {
		exact, related, err := analyzerTargetLink(ctx, reader, f, item, cv, replyTo)
		if err != nil {
			return nil, true, err
		}
		sameChat = sameChat || related
		if exact {
			if target != nil {
				return nil, true, nil
			}
			target = &analyzerTarget{ID: f.ID, Revision: f.Revision}
		}
	}
	return target, target == nil && sameChat, nil
}

func analyzerTargetLink(ctx context.Context, reader *store.Store, f store.InboxFollowup, item *store.Item, cv *store.Conversation, replyTo string) (exact, sameChat bool, err error) {
	for _, src := range f.Sources {
		if src.ConversationID != item.ConversationID || src.AccountID != item.AccountID || src.ChatNativeID != cv.NativeID {
			continue
		}
		if src.ItemID == 0 || src.ItemID == item.ID && src.ItemNativeID == item.NativeID {
			return true, true, nil
		}
		prior, err := reader.AnalyzerUnredactedItem(ctx, src.ItemID)
		if err != nil {
			return false, false, err
		}
		if prior == nil || prior.NativeID != src.ItemNativeID || prior.ArchiveReadOnly || !muxAILinkItemMatches(cv, prior, prior.Kind) {
			continue
		}
		sameChat = true
		if replyTo != "" && replyTo == prior.NativeID {
			return true, true, nil
		}
	}
	return false, sameChat, nil
}
