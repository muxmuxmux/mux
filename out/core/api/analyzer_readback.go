package api

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"most/core/store"
)

// Only an in-process platform integration can provide both a verified engine and trustworthy
// host signals. Neither is configurable through Core JSON or the assistant provider settings.
type analyzerHostConditions struct {
	Known, Awake, Idle, BatteryOkay, ThermalOkay, MemoryLow bool
	ObservedAt                                              time.Time
}

func (c *Core) backgroundAnalyzerEngine() analyzerLocalEngine {
	return c.analyzerEngineFor(false)
}

func (c *Core) analyzerEngineFor(manual bool) analyzerLocalEngine {
	if c.cfg.analyzerEngine != nil {
		return c.cfg.analyzerEngine
	}
	mode := AnalyzerBackground
	if manual {
		mode = AnalyzerForeground
	}
	engine, err := c.nativeAnalyzer.engineFor(mode)
	if err != nil {
		return nil
	}
	return engine
}

// NativeAnalyzerSample is called only by the private host ABI on existing opportunities.
func (c *Core) NativeAnalyzerSample(flags uint32) {
	c.callMu.Lock()
	if c.callsClosed {
		c.callMu.Unlock()
		return
	}
	c.callWG.Add(1)
	c.callMu.Unlock()
	defer c.callWG.Done()
	s := &analyzerHostConditions{Known: flags&16 != 0 && flags&^uint32(63) == 0, MemoryLow: flags&32 != 0,
		Awake: flags&1 != 0, Idle: flags&2 != 0, BatteryOkay: flags&4 != 0,
		ThermalOkay: flags&8 != 0, ObservedAt: c.now()}
	previous := c.nativeAnalyzerSample.Swap(s)
	if previous == nil || previous.Known != s.Known || previous.Awake != s.Awake ||
		previous.Idle != s.Idle || previous.BatteryOkay != s.BatteryOkay ||
		previous.ThermalOkay != s.ThermalOkay || previous.MemoryLow != s.MemoryLow {
		c.publish(map[string]any{"type": "analyzer.changed"})
	}
	working := c.analyzerWorking.Load()
	if reason := c.analyzerHostReasonFor(working != nil && working.manual); reason != "eligible" {
		c.nativeAnalyzer.cancelActive(analyzerStop(reason))
		return
	}
	c.offerAnalyzerOpportunity()
}

// NativeAnalyzerReadinessChanged refreshes native UI after asynchronous boot
// preparation, without exposing any profile, chat, model path, or contents.
func (c *Core) NativeAnalyzerReadinessChanged(ready bool, preparation string) {
	c.callMu.Lock()
	if c.callsClosed {
		c.callMu.Unlock()
		return
	}
	c.callWG.Add(1)
	c.callMu.Unlock()
	defer c.callWG.Done()
	c.publish(map[string]any{"type": "analyzer.changed", "runtime_available": ready, "runtime_preparation": preparation})
}

// NativeAnalyzerHasScope permits restoring the local model for an enabled profile after restart.
func (c *Core) NativeAnalyzerHasScope() bool {
	c.callMu.Lock()
	if c.callsClosed {
		c.callMu.Unlock()
		return false
	}
	c.callWG.Add(1)
	c.callMu.Unlock()
	defer c.callWG.Done()
	if c.receiptPolicy().Incognito {
		return false
	}
	profile, err := c.activeAnalyzerProfile(c.ctx, "")
	if err != nil {
		return false
	}
	scope, err := c.reads.AnalyzerScope(c.ctx, profile)
	return err == nil && scope.Enabled
}

type analyzerStop string

func (e analyzerStop) Error() string { return string(e) }

type analyzerOpportunity struct {
	profile string
	manual  bool
}

func (c *Core) analyzerHostReason() string {
	return c.analyzerHostReasonFor(false)
}

func (c *Core) analyzerHostReasonFor(manual bool) string {
	if c.analyzerEngineFor(manual) == nil {
		return "runtime_unavailable"
	}
	if c.receiptPolicy().Incognito {
		return "incognito"
	}
	return c.analyzerSignalReasonFor(manual)
}

func (c *Core) analyzerSignalReasonFor(manual bool) string {
	var s analyzerHostConditions
	if c.cfg.analyzerConditions != nil {
		s = c.cfg.analyzerConditions()
	} else if sample := c.nativeAnalyzerSample.Load(); sample != nil {
		s = *sample
	}
	age := c.now().Sub(s.ObservedAt)
	switch {
	case age < 0 || age > time.Minute:
		return "host_conditions_unknown"
	case s.MemoryLow:
		return "device_memory"
	case !s.Known:
		return "host_conditions_unknown"
	case !s.Awake:
		return "device_asleep"
	case !s.BatteryOkay:
		return "device_power"
	case !s.ThermalOkay:
		return "device_thermal"
	case !manual && !s.Idle:
		return "device_in_use"
	default:
		return "eligible"
	}
}

func analyzerCancellationReason(err error) (string, bool) {
	var stop analyzerStop
	switch {
	case errors.As(err, &stop):
		return string(stop), true
	case errors.Is(err, store.ErrInboxFollowupProfile):
		return "active_profile_changed", true
	case errors.Is(err, store.ErrAnalyzerScopeChanged):
		return "analyzer_access_changed", true
	case errors.Is(err, context.Canceled):
		return "run_interrupted", true
	default:
		return "", false
	}
}

func (c *Core) offerAnalyzerOpportunity() {
	if c.ctx.Err() != nil || c.analyzerHostReason() != "eligible" {
		return
	}
	profile, err := c.activeAnalyzerProfile(c.ctx, "")
	if err == nil {
		c.startAnalyzerOpportunity(profile, false)
	}
}

func (c *Core) startAnalyzerOpportunity(profile string, manual bool) bool {
	c.callMu.Lock()
	opportunity := &analyzerOpportunity{profile: profile, manual: manual}
	if c.callsClosed || c.ctx.Err() != nil || !c.analyzerWorking.CompareAndSwap(nil, opportunity) {
		c.callMu.Unlock()
		return false
	}
	c.sourcesWG.Add(1)
	c.callMu.Unlock()
	c.publish(map[string]any{"type": "analyzer.changed", "profile_id": profile})
	go func() {
		defer c.sourcesWG.Done()
		defer func() {
			c.analyzerWorking.Store(nil)
			c.publish(map[string]any{"type": "analyzer.changed", "profile_id": profile})
			c.wakeReminderLoop()
		}()
		if _, err := c.activeAnalyzerProfile(c.ctx, profile); err != nil || c.analyzerHostReasonFor(manual) != "eligible" {
			return
		}
		scope, err := c.reads.AnalyzerScope(c.ctx, profile)
		if err != nil || !scope.Enabled {
			return
		}
		engine := c.analyzerEngineFor(manual)
		if !manual {
			if profile == store.GlobalProfile {
				if used, err := c.runFollowupSyncReview(c.ctx, engine); used || err != nil {
					if err != nil && c.ctx.Err() == nil {
						c.log.Warn().Msg("Follow-up sync review did not complete")
					}
					return
				}
			}
			if used, err := c.runTargetedFollowupOpportunity(c.ctx, profile, engine); used || err != nil {
				if err != nil && c.ctx.Err() == nil {
					c.log.Warn().Msg("Targeted Analyzer opportunity did not complete")
				}
				return
			}
		}
		if err := c.runAnalyzerBatch(c.ctx, profile, engine, manual); err != nil && c.ctx.Err() == nil {
			c.log.Warn().Msg("Analyzer opportunity did not complete")
		}
	}()
	return true
}

func (c *Core) runAnalyzerNow(ctx context.Context, profile string) (string, error) {
	if reason := c.analyzerHostReasonFor(true); reason != "eligible" {
		return reason, nil
	}
	scope, err := c.reads.AnalyzerScope(ctx, profile)
	if err != nil {
		return "", err
	}
	if !scope.Enabled {
		return "disabled", nil
	}
	now := c.now().In(c.location())
	calls, err := c.reads.AnalyzerCalls(ctx, profile, now.Format(time.DateOnly))
	if err != nil {
		return "", err
	}
	if calls >= 8 {
		return "daily_budget", nil
	}
	due, err := c.reads.AnalyzerManualWindow(ctx, profile)
	if err != nil {
		return "", err
	}
	switch {
	case c.analyzerWorking.Load() != nil:
		return "running", nil
	case due == 0:
		return "queue_empty", nil
	case due > now.UnixMilli():
		return "recent_run", nil
	case c.startAnalyzerOpportunity(profile, true):
		return "started", nil
	default:
		return "running", nil
	}
}

func (c *Core) activeAnalyzerProfile(ctx context.Context, expected string) (string, error) {
	prefs, err := c.reads.Prefs(ctx, "")
	if err != nil {
		return "", err
	}
	active := analyzerProfileOf(prefs)
	if expected != "" && expected != active {
		return "", store.ErrInboxFollowupProfile
	}
	return active, c.checkCompareProfile(ctx, active)
}

func analyzerProfileOf(prefs map[string]string) string {
	if active := prefs["profile.active"]; active != "" {
		return active
	}
	return store.GlobalProfile
}

type analyzerReadbackParams struct {
	Profile        string  `json:"profile_id"`
	Generation     *int64  `json:"generation"`
	Enabled        *bool   `json:"enabled"`
	ItemID         int64   `json:"item_id"`
	ActivityID     int64   `json:"activity_id"`
	PreviewSources bool    `json:"preview_sources"`
	ReviewRevision string  `json:"review_revision"`
	EvalRevision   string  `json:"eval_revision"`
	SourceIDs      []int64 `json:"source_ids"`
	IncludeContext bool    `json:"include_context"`
	Text           string  `json:"text"`
}

type analyzerStatus struct {
	Profile          string `json:"profile_id"`
	Enabled          bool   `json:"enabled"`
	Generation       int64  `json:"generation"`
	RuntimeAvailable bool   `json:"runtime_available"`
	Reason           string `json:"reason"`
	CallLimit        int    `json:"call_limit"`
	CallsToday       int    `json:"calls_today"`
}

type analyzerReviewView struct {
	ItemID         int64                  `json:"item_id"`
	TS             int64                  `json:"ts"`
	Decision       string                 `json:"decision"`
	Title          string                 `json:"title"`
	Progress       string                 `json:"progress"`
	FollowupID     int64                  `json:"followup_id"`
	Revision       int64                  `json:"revision"`
	Evidence       inboxFollowupEvidence  `json:"evidence"`
	ReviewRevision string                 `json:"review_revision"`
	NextAction     string                 `json:"next_action,omitempty"`
	TrackingLink   *inboxFollowupLinkView `json:"tracking_link,omitempty"`
}

func (c *Core) analyzerStatus(ctx context.Context, profile string) (analyzerStatus, error) {
	view := analyzerStatus{Profile: profile, RuntimeAvailable: c.backgroundAnalyzerEngine() != nil, CallLimit: 8}
	scope, err := c.reads.AnalyzerScope(ctx, profile)
	if err != nil {
		return view, err
	}
	view.Enabled, view.Generation = scope.Enabled, scope.Generation
	view.Reason = c.analyzerHostReason()
	if c.receiptPolicy().Incognito {
		view.Reason = "incognito"
	} else if !view.Enabled {
		view.Reason = "disabled"
	}
	view.CallsToday, err = c.reads.AnalyzerCalls(ctx, profile, c.now().In(c.location()).Format(time.DateOnly))
	if err != nil {
		return view, err
	}
	return view, nil
}

func (c *Core) setAnalyzerEnabled(ctx context.Context, profile string, p analyzerReadbackParams) error {
	if p.Profile == "" || p.Generation == nil || p.Enabled == nil {
		return errors.New("provide the active profile, Analyzer generation and enabled setting")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Store.SetAnalyzerEnabled(ctx, profile, *p.Generation, *p.Enabled)
}

func (c *Core) readAnalyzerReviews(ctx context.Context, profile string) ([]analyzerReviewView, error) {
	out := make([]analyzerReviewView, 0)
	if c.receiptPolicy().Incognito {
		return out, nil
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return nil, err
	}
	initialScope, err := c.reads.AnalyzerScope(ctx, profile)
	if err != nil {
		return nil, err
	}
	reviews, err := c.reads.AnalyzerReviews(ctx, profile)
	if err != nil {
		return nil, err
	}
	for _, r := range reviews {
		it, err := analyzerCurrentItem(ctx, c.reads, profile, members, r.Ref)
		if err != nil {
			return nil, err
		}
		if it == nil {
			continue
		}
		var p analyzerProposal
		if json.Unmarshal([]byte(r.Proposal), &p) != nil || p.Decision == "noop" {
			continue
		}
		if p.Ref != it.ID || !validAnalyzerProposalFields(p) {
			continue
		}
		var trackingEvidence *store.AnalyzerTrackingEvidence
		var valid bool
		if p.Decision == "tracking_update" {
			trackingEvidence, err = c.currentAnalyzerTracking(ctx, c.reads, members, profile, p, it)
			valid = trackingEvidence != nil
		} else {
			valid, err = analyzerTargetCurrent(ctx, c.reads, profile, p, it)
		}
		if err != nil {
			return nil, err
		}
		if !valid {
			continue
		}
		e, err := c.followupEvidence(ctx, members, profile, store.InboxFollowupSource{ConversationID: it.ConversationID, ItemID: it.ID}, false)
		if errors.Is(err, errInboxFollowupSource) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if e.Link == "" {
			continue
		}
		view := analyzerReviewView{ItemID: it.ID, TS: r.TS, Decision: p.Decision, Title: p.Title, Progress: p.Progress, NextAction: p.NextAction,
			FollowupID: p.FollowupID, Revision: p.Revision, Evidence: e, ReviewRevision: analyzerReviewRevision(profile, initialScope.Generation, r)}
		if trackingEvidence != nil {
			view.Title = trackingEvidence.Title
			changedValue := p.Tracking.Fact.Value
			if trackingEvidence.Previous != nil {
				changedValue = trackingEvidence.Previous.Value + " → " + changedValue
			}
			view.Progress = "Expected delivery: " + changedValue
			if p.Tracking.Fact.Field == "departure_gate" {
				view.Progress = "Departure gate: " + changedValue
			}
			link := store.InboxFollowupLink{Kind: "tracking", ID: trackingEvidence.WitnessID, ConversationID: trackingEvidence.ConversationID, Anchor: trackingEvidence.Anchor}
			if key := c.muxAILinkKey(ctx, false); key != nil {
				view.TrackingLink = &inboxFollowupLinkView{Kind: link.Kind, ID: link.ID, ConversationID: link.ConversationID,
					Title: trackingEvidence.Title, Link: typedFollowupToken(profile, link).url(key)}
			}
		}
		out = append(out, view)
		if len(out) == 50 {
			break
		}
	}
	scope, err := c.reads.AnalyzerScope(ctx, profile)
	if err != nil {
		return nil, err
	}
	if scope.Generation != initialScope.Generation || c.receiptPolicy().Incognito {
		return []analyzerReviewView{}, nil
	}
	return out, nil
}

func (c *Core) handleAnalyzerReadback(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	p, err := parse[analyzerReadbackParams](raw)
	if err != nil {
		return nil, err
	}
	profile, err := c.activeAnalyzerProfile(ctx, p.Profile)
	if err != nil {
		return nil, err
	}
	switch method {
	case "analyzer.eval_preview", "analyzer.eval_export":
		if p.Profile == "" || p.ActivityID <= 0 {
			return nil, errAnalyzerEvalUnavailable
		}
		preview, err := c.analyzerEvalPreview(ctx, profile, p.ActivityID)
		if err != nil || method == "analyzer.eval_preview" {
			return preview, err
		}
		return exportAnalyzerEval(preview, p.EvalRevision, p.SourceIDs, p.IncludeContext)
	case "analyzer.prompt":
		return c.readAnalyzerPrompt(ctx, profile, p.ActivityID)
	case "analyzer.run_now":
		if p.Profile == "" {
			return nil, errors.New("provide the active Analyzer profile")
		}
		reason, err := c.runAnalyzerNow(ctx, profile)
		return map[string]string{"reason": reason}, err
	case "analyzer.activity":
		view, err := c.readAnalyzerActivityWithPreview(ctx, profile, p.PreviewSources)
		if err != nil {
			return nil, err
		}
		return view, c.checkCompareProfile(ctx, profile)
	case "analyzer.resolve":
		return c.resolveAnalyzerReview(ctx, profile, p)
	case "analyzer.set_enabled":
		if err := c.setAnalyzerEnabled(ctx, profile, p); err != nil {
			return nil, err
		}
		c.nativeAnalyzer.cancelActive(analyzerStop("analyzer_access_changed"))
		c.publishNextTimer()
		c.publish(map[string]any{"type": "analyzer.changed", "profile_id": profile, "access_changed": true})
	case "analyzer.reviews":
		view, err := c.readAnalyzerReviews(ctx, profile)
		if err != nil {
			return nil, err
		}
		return view, c.checkCompareProfile(ctx, profile)
	}
	view, err := c.analyzerStatus(ctx, profile)
	if err != nil {
		return nil, err
	}
	return view, c.checkCompareProfile(ctx, profile)
}

func (c *Core) checkAnalyzerDispatch(ctx context.Context, batch store.AnalyzerBatch) error {
	if c.receiptPolicy().Incognito {
		return analyzerStop("incognito")
	}
	if _, err := c.activeAnalyzerProfile(ctx, batch.Profile); err != nil {
		return err
	}
	scope, err := c.reads.AnalyzerScope(ctx, batch.Profile)
	if err != nil {
		return err
	}
	if scope.Generation != batch.Generation || !scope.Enabled {
		return store.ErrAnalyzerScopeChanged
	}
	return nil
}

// Only the in-process loop uses this deadline. Android's OS alarm continues
// to use the existing exact schedule list, even when a batch is pending.
func (c *Core) nextAnalyzerLoopDue() int64 {
	if c.analyzerWorking.Load() != nil || c.analyzerHostReason() != "eligible" {
		return 0
	}
	ctx := c.ctx
	profile, err := c.activeAnalyzerProfile(ctx, "")
	if err != nil {
		return 0
	}
	now := c.now().In(c.location())
	due, err := c.reads.AnalyzerNextWindow(ctx, profile)
	if err != nil || due <= now.UnixMilli() {
		// A ready batch already had an opportunity. Do not spin if the last
		// attempt failed before a model call. Existing host callbacks retry it.
		return 0
	}
	if calls, err := c.reads.AnalyzerCalls(ctx, profile, now.Format(time.DateOnly)); err != nil || calls >= 8 {
		return 0
	}
	return due
}
