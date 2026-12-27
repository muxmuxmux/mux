package api

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"most/core/muxrules"
	"most/core/store"
)

// Only the platform integration supplies host samples.
type analyzerHostConditions struct {
	Known, Awake, Idle, BatteryOkay, ThermalOkay, MemoryLow, NetworkOkay bool
	ObservedAt                                                           time.Time
}

func (c *Core) backgroundAnalyzerEngine() analyzerLocalEngine {
	return c.analyzerEngineFor(false)
}

func (c *Core) analyzerEngineFor(manual bool) analyzerLocalEngine {
	if c.cfg.analyzerEngine != nil {
		return c.cfg.analyzerEngine
	}
	profile, err := c.activeAnalyzerProfile(c.ctx, "")
	if err != nil {
		return nil
	}
	route, reason := c.analyzerProviderReason(c.ctx, profile)
	if reason != "eligible" {
		return nil
	}
	engine := analyzerProviderEngine{route: route}
	if !route.local() {
		engine.backend, err = c.muxAIEndpoint(route.account)
		if err != nil {
			return nil
		}
		return engine
	}
	if !c.muxAIGraniteInstalled() {
		return nil
	}
	mode := AnalyzerBackground
	if manual {
		mode = AnalyzerForeground
	}
	engine.native = func(ctx context.Context) (analyzerRuntimeEngine, error) {
		if err := engine.checkRoute(ctx, c.reads, profile); err != nil {
			return analyzerRuntimeEngine{}, err
		}
		if err := c.ensureMuxAIGranite(ctx); err != nil {
			return analyzerRuntimeEngine{}, errAnalyzerNativeUnavailable
		}
		return c.nativeAnalyzer.engineFor(mode)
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
	// The sample's age is taken on the wall clock: Go's monotonic clock stops while the device
	// sleeps, so a sample from before a sleep would otherwise still read as fresh after it.
	s := &analyzerHostConditions{Known: flags&16 != 0 && flags&^uint32(127) == 0, MemoryLow: flags&32 != 0,
		Awake: flags&1 != 0, Idle: flags&2 != 0, BatteryOkay: flags&4 != 0,
		ThermalOkay: flags&8 != 0, NetworkOkay: flags&64 != 0, ObservedAt: c.now().Round(0)}
	previous := c.nativeAnalyzerSample.Swap(s)
	if previous == nil || previous.Known != s.Known || previous.Awake != s.Awake ||
		previous.Idle != s.Idle || previous.BatteryOkay != s.BatteryOkay ||
		previous.ThermalOkay != s.ThermalOkay || previous.MemoryLow != s.MemoryLow || previous.NetworkOkay != s.NetworkOkay {
		c.publish(map[string]any{"type": "analyzer.changed"})
	}
	working := c.analyzerWorking.Load()
	if reason := c.analyzerHostReasonFor(working != nil && working.manual); reason != "eligible" {
		c.cancelAnalyzerOpportunity(reason)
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

type analyzerStop string

func (e analyzerStop) Error() string { return string(e) }

type analyzerOpportunity struct {
	profile  string
	manual   bool
	cancel   context.CancelCauseFunc
	provider atomic.Pointer[analyzerProviderRoute]
	sources  atomic.Pointer[[]analyzerDispatchSource]
}

type analyzerDispatchSource struct {
	conversation int64
	native       string
}

func (c *Core) cancelAnalyzerOpportunity(reason string) {
	if active := c.analyzerWorking.Load(); active != nil && active.cancel != nil {
		active.cancel(analyzerStop(reason))
	}
}

func (c *Core) analyzerProviderChanged() {
	if active := c.analyzerWorking.Load(); active != nil {
		if prior := active.provider.Load(); prior != nil {
			route, err := readAnalyzerProviderRoute(c.ctx, c.reads)
			if err != nil || route.binding != prior.binding {
				active.cancel(analyzerStop("provider_changed"))
			}
		}
	}
	c.publish(map[string]any{"type": "analyzer.changed"})
	c.wakeReminderLoop()
}

func (c *Core) analyzerSourceChanged(event map[string]any) {
	active := c.analyzerWorking.Load()
	if active == nil {
		return
	}
	tracked := active.sources.Load()
	if tracked == nil {
		return
	}
	conversation, _ := event["conversation_id"].(int64)
	native, _ := event["native_id"].(string)
	for _, source := range *tracked {
		if source.conversation == conversation && (event["type"] != "item.changed" || native == source.native) {
			active.cancel(analyzerStop("analyzer_access_changed"))
			return
		}
	}
}

func (c *Core) trackAnalyzerSources(ctx context.Context, profile string, refs []store.AnalyzerRef) error {
	sources, err := resolveAnalyzerDispatchSources(ctx, c.reads, profile, refs)
	if err != nil {
		return err
	}
	if active := c.analyzerWorking.Load(); active != nil && active.profile == profile {
		active.sources.Store(&sources)
	}
	return context.Cause(ctx)
}

func (c *Core) analyzerHostReason() string {
	return c.analyzerHostReasonFor(false)
}

func (c *Core) analyzerHostReasonFor(manual bool) string {
	if c.receiptPolicy().Incognito {
		return "incognito"
	}
	local := c.cfg.analyzerEngine != nil
	if !local {
		profile, err := c.activeAnalyzerProfile(c.ctx, "")
		if err != nil {
			return "analyzer_access_changed"
		}
		route, reason := c.analyzerProviderReason(c.ctx, profile)
		if reason != "eligible" {
			return reason
		}
		if c.muxAIBackground(c.ctx).Mode == muxrules.ModeOff {
			return "background_off"
		}
		if route.local() {
			return "provider_tools_unavailable"
		}
	}
	if c.analyzerEngineFor(manual) == nil {
		return "runtime_unavailable"
	}
	return c.analyzerSignalReasonFor(manual, local)
}

func (c *Core) analyzerSignalReasonFor(manual, local bool) string {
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
	case local && s.MemoryLow:
		return "device_memory"
	case !s.Known:
		return "host_conditions_unknown"
	case !s.Awake:
		return "device_asleep"
	case !s.BatteryOkay:
		return "device_power"
	case local && !s.ThermalOkay:
		return "device_thermal"
	case !local && !s.NetworkOkay:
		return "device_offline"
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
	if c.ctx.Err() != nil || c.analyzerWorking.Load() != nil || c.analyzerHostReason() != "eligible" {
		return
	}
	profile, err := c.activeAnalyzerProfile(c.ctx, "")
	if err == nil {
		if c.cfg.analyzerEngine == nil {
			now := c.now().In(c.location())
			due, _, err := c.incomingWindow(c.ctx, profile, now, false)
			if err != nil || due == 0 || due > now.UnixMilli() {
				return
			}
		}
		c.startAnalyzerOpportunity(profile, false)
	}
}

func (c *Core) startAnalyzerOpportunity(profile string, manual bool) bool {
	ctx, cancel := context.WithCancelCause(c.ctx)
	c.callMu.Lock()
	opportunity := &analyzerOpportunity{profile: profile, manual: manual, cancel: cancel}
	if c.callsClosed || c.ctx.Err() != nil || !c.analyzerWorking.CompareAndSwap(nil, opportunity) {
		c.callMu.Unlock()
		cancel(nil)
		return false
	}
	c.sourcesWG.Add(1)
	c.callMu.Unlock()
	c.publish(map[string]any{"type": "analyzer.changed", "profile_id": profile})
	go func() {
		defer c.sourcesWG.Done()
		defer cancel(nil)
		defer func() {
			c.analyzerWorking.Store(nil)
			c.publish(map[string]any{"type": "analyzer.changed", "profile_id": profile})
			c.wakeReminderLoop()
		}()
		if _, err := c.activeAnalyzerProfile(ctx, profile); err != nil || c.analyzerHostReasonFor(manual) != "eligible" {
			return
		}
		scope, err := c.reads.AnalyzerScope(ctx, profile)
		if err != nil || !scope.Enabled {
			return
		}
		engine := c.analyzerEngineFor(manual)
		if selected, ok := engine.(analyzerProviderEngine); ok {
			opportunity.provider.Store(&selected.route)
			if err := c.runIncomingMuxAITurn(ctx, profile, selected, manual); err != nil && c.ctx.Err() == nil {
				c.log.Warn().Msg("Incoming Mux AI turn did not complete")
			}
			return
		}
		// Injected offline fixtures still exercise the historical decoder and queue contracts.
		if err := c.runAnalyzerBatch(ctx, profile, engine, manual); err != nil && c.ctx.Err() == nil {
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
	due, blocked, err := c.analyzerWindow(ctx, profile, now, true)
	if err != nil {
		return "", err
	}
	if blocked != "" {
		return blocked, nil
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
	Approval       string  `json:"provider_approval"`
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
	ProviderLabel    string `json:"provider_label,omitempty"`
	ProviderModel    string `json:"provider_model,omitempty"`
	ProviderApproval string `json:"provider_approval,omitempty"`
	ProviderLocal    bool   `json:"provider_local,omitempty"`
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
	view := analyzerStatus{Profile: profile, CallLimit: 8}
	scope, err := c.reads.AnalyzerScope(ctx, profile)
	if err != nil {
		return view, err
	}
	view.Enabled, view.Generation = scope.Enabled, scope.Generation
	view.Reason = c.analyzerHostReason()
	view.RuntimeAvailable = c.backgroundAnalyzerEngine() != nil
	now := c.now().In(c.location())
	if c.cfg.analyzerEngine == nil {
		route, err := readAnalyzerProviderRoute(ctx, c.reads)
		if err != nil {
			return view, err
		}
		view.Enabled = route.permits(scope)
		view.ProviderLabel = analyzerDisplayLabel(route.account.Label)
		view.ProviderModel = analyzerDisplayLabel(route.account.Model)
		view.ProviderLocal = route.local()
		if route.local() {
			view.RuntimeAvailable = false
		}
		if !c.receiptPolicy().Incognito {
			view.ProviderApproval = route.confirmation(profile, scope.Generation)
		}
		mode := c.muxAIBackground(ctx)
		view.CallLimit = 0
		if mode.Budgeted() {
			view.CallLimit = mode.Limits.DailyRuns
		}
		_, blocked, calls, err := c.incomingBlock(ctx, profile, route, now)
		if err != nil {
			return view, err
		}
		view.CallsToday = calls
		if view.Reason == "eligible" && blocked != "" {
			view.Reason = blocked
		}
	} else {
		view.CallsToday, err = c.reads.LegacyAnalyzerCalls(ctx, profile, now.Format(time.DateOnly))
		if err != nil {
			return view, err
		}
	}
	if c.receiptPolicy().Incognito {
		view.Reason = "incognito"
	} else if !scope.Enabled {
		view.Reason = "disabled"
	}
	return view, nil
}

func (c *Core) setAnalyzerEnabled(ctx context.Context, profile string, p analyzerReadbackParams) error {
	if p.Profile == "" || p.Generation == nil || p.Enabled == nil {
		return errors.New("provide the active profile, Analyzer generation and enabled setting")
	}
	c.muxai.providersMu.Lock()
	defer c.muxai.providersMu.Unlock()
	var approval string
	if *p.Enabled && c.cfg.analyzerEngine == nil {
		if c.receiptPolicy().Incognito {
			return analyzerStop("incognito")
		}
		scope, err := c.reads.AnalyzerScope(ctx, profile)
		if err != nil {
			return err
		}
		if scope.Generation != *p.Generation {
			return store.ErrAnalyzerScopeChanged
		}
		route, err := readAnalyzerProviderRoute(ctx, c.reads)
		if err != nil {
			return err
		}
		if route.binding == "" || route.confirmation(profile, *p.Generation) != p.Approval {
			return analyzerStop("provider_approval_required")
		}
		if route.revision == "" {
			if err := c.selectMuxAIProviderLocked(route.account.ID, ""); err != nil {
				return err
			}
			route, err = readAnalyzerProviderRoute(ctx, c.reads)
			if err != nil {
				return err
			}
			if route.binding == "" || route.revision == "" {
				return analyzerStop("provider_approval_required")
			}
		}
		approval = route.binding
	}
	return c.Store.SetAnalyzerProviderEnabled(ctx, profile, *p.Generation, *p.Enabled, approval)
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
		c.cancelAnalyzerOpportunity("analyzer_access_changed")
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

func (c *Core) recheckAnalyzerSources(ctx context.Context, profile string, refs []store.AnalyzerRef) error {
	return recheckAnalyzerSources(ctx, c.reads, profile, refs)
}

func recheckAnalyzerSources(ctx context.Context, reader *store.Store, profile string, refs []store.AnalyzerRef) error {
	_, err := resolveAnalyzerDispatchSources(ctx, reader, profile, refs)
	return err
}

func resolveAnalyzerDispatchSources(ctx context.Context, reader *store.Store, profile string, refs []store.AnalyzerRef) ([]analyzerDispatchSource, error) {
	if len(refs) == 0 {
		return nil, context.Cause(ctx)
	}
	members, err := reader.LoadMembership(ctx)
	if err != nil {
		return nil, err
	}
	sources := make([]analyzerDispatchSource, 0, len(refs))
	for _, ref := range refs {
		item, err := analyzerCurrentItem(ctx, reader, profile, members, ref)
		if err != nil {
			return nil, err
		}
		if item == nil {
			return nil, analyzerStop("analyzer_access_changed")
		}
		sources = append(sources, analyzerDispatchSource{item.ConversationID, item.NativeID})
	}
	return sources, context.Cause(ctx)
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
	if c.cfg.analyzerEngine == nil {
		due, _, err := c.incomingWindow(ctx, profile, now, false)
		if err != nil {
			return 0
		}
		// A due batch may have become eligible during a burst, a host transition, or while
		// the prior worker released its lease. The timer must still service overdue work.
		return due
	}
	due, err := c.reads.AnalyzerNextWindow(ctx, profile)
	if err != nil || due <= now.UnixMilli() {
		// A ready batch already had an opportunity. Do not spin if the last
		// attempt failed before a model call. Existing host callbacks retry it.
		return 0
	}
	if calls, err := c.reads.LegacyAnalyzerCalls(ctx, profile, now.Format(time.DateOnly)); err != nil || calls >= 8 {
		return 0
	}
	return due
}
