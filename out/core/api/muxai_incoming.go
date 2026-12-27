package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"most/core/muxai"
	"most/core/muxrules"
	"most/core/otp"
	"most/core/prompts"
	"most/core/store"
	"most/core/toolbroker"
)

const (
	incomingTurnPrefix = "incoming_"
	incomingPromptPath = "muxai/background-incoming/request.mustache"
	incomingAuditKind  = store.IncomingAuditKind
	incomingExcerptMax = 500
	incomingInputBytes = 8 << 10
	incomingTurnLimit  = 90 * time.Second // strictly inside the two-minute Store lease
)

var incomingMatterTools = []string{
	"mux.search_matters", "mux.get_matters", "mux.create_matter", "mux.update_matter",
	"mux.find_matter_tracking", "mux.update_matter_tracking",
	muxai.NotifyMatterTool,
}

type muxAIIncomingSource struct {
	Kind           string `json:"kind"`
	ItemID         int64  `json:"id"`
	ConversationID int64  `json:"conversation_id"`
	Excerpt        string `json:"excerpt"`
}

// incomingExcerpt is the text of an item given to the model. An event's times carry the device's
// UTC offset (mux-ai.md "Date and time").
func (c *Core) incomingExcerpt(it *store.Item) []rune {
	text := it.Summary
	if it.Kind == "event" {
		if event, ok := eventPayload(it); ok {
			text = analyzerEventExcerpt(it, event, c.location())
		}
	}
	return []rune(text)
}

// incomingPreview is the part of an item's excerpt the model was given, from its retained length.
func (c *Core) incomingPreview(it *store.Item, shown int) string {
	excerpt := c.incomingExcerpt(it)
	if it.Kind == "event" && shown < incomingExcerptMax {
		// The whole event was given. Its excerpt is as long as its zone offsets are written, so
		// a length retained under another offset would cut it short.
		shown = incomingExcerptMax
	}
	return string(excerpt[:min(len(excerpt), shown)])
}

func incomingSourceExcluded(it *store.Item) bool {
	if it == nil {
		return true
	}
	if it.Kind == "event" {
		_, ok := eventPayload(it)
		return !ok
	}
	return strings.TrimSpace(it.Summary) == "" || otp.Score(otp.Input{Text: it.Summary, SenderName: it.SenderName}) != nil
}

type muxAIIncomingResult struct {
	Card           string       `json:"card"`
	TurnID         string       `json:"turn_id"`
	ProfileID      string       `json:"profile_id"`
	InputCount     int          `json:"input_count"`
	Status         muxai.Status `json:"status"`
	Reason         string       `json:"reason,omitempty"`
	ProviderStatus int          `json:"provider_status,omitempty"`
}

func (c *Core) runIncomingMuxAITurn(ctx context.Context, profile string, engine analyzerProviderEngine, manual bool) error {
	mode := c.muxAIBackground(ctx)
	if mode.Mode == muxrules.ModeOff || engine.backend == nil || engine.route.local() {
		return nil
	}
	now := c.now().In(c.location())
	if _, reason, _, err := c.incomingBlock(ctx, profile, engine.route, now); err != nil || reason != "" {
		return err
	}
	budget := incomingRunBudget(mode, profile, engine.route.account.ID, now)
	batch, err := c.Store.ReserveIncomingBatch(ctx, profile, now, manual)
	if err != nil || batch.ID == 0 {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		if err := c.Store.ReleaseAnalyzerBatch(cleanup, batch); err != nil {
			c.log.Warn().Msg("Incoming Mux AI lease release failed")
		}
	}()
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return err
	}
	var refs, skipped []store.AnalyzerRef
	var inputs []muxAIIncomingSource
	var audit []store.AnalyzerPromptCandidate
	var conversations []string
	inputBytes := 2
	for _, ref := range batch.Refs {
		item, err := analyzerCurrentItem(ctx, c.reads, profile, members, ref)
		if err != nil {
			return err
		}
		if incomingSourceExcluded(item) {
			skipped = append(skipped, ref)
			continue
		}
		if len(refs) >= store.IncomingBatchInputLimit {
			continue
		}
		text := c.incomingExcerpt(item)
		text = text[:min(len(text), incomingExcerptMax)]
		input := muxAIIncomingSource{Kind: item.Kind, ItemID: item.ID, ConversationID: item.ConversationID, Excerpt: string(text)}
		encoded, err := json.Marshal(input)
		if err != nil {
			return err
		}
		if inputBytes+len(encoded)+1 > incomingInputBytes {
			continue
		}
		inputBytes += len(encoded) + 1
		refs = append(refs, ref)
		inputs = append(inputs, input)
		audit = append(audit, store.AnalyzerPromptCandidate{Ref: ref.ItemID, ExcerptRunes: len(text)})
		conversation := idStr(item.ConversationID)
		if !slices.Contains(conversations, conversation) {
			conversations = append(conversations, conversation)
		}
	}
	validateStore := func(ctx context.Context, reader *store.Store) error {
		if err := context.Cause(ctx); err != nil {
			return err
		}
		if err := engine.checkRoute(ctx, reader, profile); err != nil {
			return err
		}
		if reason := c.analyzerSignalReasonFor(manual, false); reason != "eligible" {
			return analyzerStop(reason)
		}
		return recheckAnalyzerSources(ctx, reader, profile, refs)
	}
	validate := func(ctx context.Context) error {
		if c.receiptPolicy().Incognito {
			return analyzerStop("incognito")
		}
		if c.muxAIBackground(ctx).Mode == muxrules.ModeOff {
			return analyzerStop("background_off")
		}
		if err := c.Store.CheckIncomingBatch(ctx, batch, c.now().UnixMilli(), refs); err != nil {
			return err
		}
		return validateStore(ctx, c.reads)
	}
	finish := func(ctx context.Context, consumed []store.AnalyzerRef, replies ...store.IncomingReplySuggestion) error {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.receiptPolicyLocked().Incognito {
			return analyzerStop("incognito")
		}
		return c.Store.FinishIncomingBatch(ctx, batch, c.now().UnixMilli(), consumed, func(reader *store.Store) error {
			if len(replies) > 0 {
				raw, err := reader.Meta(ctx, muxAIBackgroundMeta)
				if err != nil {
					return err
				}
				if muxrules.ParseStoredBackground(raw).Mode == muxrules.ModeOff {
					return analyzerStop("background_off")
				}
			}
			return validateStore(ctx, reader)
		}, replies...)
	}
	if len(refs) == 0 {
		return finish(ctx, skipped)
	}
	if err := c.trackAnalyzerSources(ctx, profile, refs); err != nil {
		return err
	}
	if err := validate(ctx); err != nil {
		return err
	}
	turnID := incomingTurnPrefix + idStr(batch.ID)
	history, err := c.muxAIHistory()
	if err != nil {
		return err
	}
	c.muxai.followupTools.Do(c.registerMuxAIFollowupTools)
	const matterScope = toolbroker.ScopeMatterWrite
	actions := []toolbroker.Scope{matterScope}
	grant := toolbroker.Grant{Profiles: []string{profile}, AllAccounts: true, Conversations: conversations,
		Tools: incomingMatterTools, Scopes: []toolbroker.Scope{toolbroker.ScopeMatterBackground, matterScope}}
	principal, err := c.openAssistantToolSession(toolbroker.Session{Source: toolbroker.SourceMuxAIBackground, ID: turnID, Grant: grant})
	if err != nil {
		return err
	}
	defer c.muxAIBroker().Close(principal)
	if err := c.muxAIBroker().SetIntent(principal, actions); err != nil {
		return err
	}
	registry := &muxai.BrokerRegistry{Broker: c.muxAIBroker(), Principal: principal, Profile: profile, Intent: actions, Zone: c.muxAIZone}
	data, err := json.Marshal(inputs)
	if err != nil {
		return err
	}
	session := &muxAIMemSession{items: []muxai.Item{{ID: "input_" + turnID, Kind: muxai.KindEvidence,
		Trust: muxai.TrustUntrustedData, Result: data}}}
	var charged bool
	provider := incomingCheckedProvider{Provider: engine.backend, before: func(ctx context.Context) error {
		if err := validate(ctx); err != nil {
			return err
		}
		if !charged {
			ok, err := c.Store.ChargeIncomingSourceCall(ctx, batch, c.now().In(c.location()), refs, func(ctx context.Context, tx *sql.Tx) error {
				reason, err := muxrules.ReserveRunIn(ctx, tx, budget)
				if err == nil && reason != "" {
					return analyzerStop(reason)
				}
				return err
			})
			if err != nil {
				return err
			}
			if !ok {
				return errAnalyzerNoCall
			}
			charged = true
			if err := c.recordAnalyzerOwnerDispatch(ctx, batch, refs); err != nil {
				return err
			}
			if err := c.Store.AppendAnalyzerActivity(ctx, batch, store.AnalyzerActivity{TS: c.now().UnixMilli(), Phase: "model_started",
				Reason: incomingAuditKind, Refs: refs, Prompt: &store.AnalyzerPromptAudit{Template: incomingAuditKind, ScopeGeneration: batch.Generation, Candidates: audit}}); err != nil {
				return err
			}
		}
		return validate(ctx)
	}}
	settings := mode.Run()
	replyRegistry := &incomingReplyRegistry{core: c, batch: batch, turn: turnID, account: engine.route.account.ID,
		refs: refs, validate: validate}
	turn := &muxai.Turn{
		Principal: muxai.Principal{Profile: profile, Account: engine.route.account.ID, TurnID: turnID, Epoch: 1, Background: true,
			Intent: muxai.IntentScope{Actions: map[string]bool{string(matterScope): true, incomingReplyIntent: true}}},
		Provider: provider, Model: engine.route.account.Model, Instructions: prompts.MustRender(incomingPromptPath, nil),
		ContextLimit: 24000, MaxOutput: 1024, MaxCalls: settings.Calls, MaxTokens: settings.Tokens, PreserveContext: true,
		Registries: muxai.Registries{incomingMatterRegistry{registry, validate}, replyRegistry}, Session: session, ValidateScope: validate,
		Now: c.now, Zone: c.muxAIZone, Hooks: muxai.Hooks{OnReasoningSummary: func(string, string) {}},
		ContextItems: func(ctx context.Context) ([]muxai.Item, error) {
			call := &toolbroker.Call{Profile: profile, SessionID: turnID, Source: toolbroker.SourceMuxAIBackground, Grant: grant}
			item, _, err := c.matterOverviewItem(ctx, call)
			if err != nil {
				return nil, err
			}
			return []muxai.Item{item}, nil
		},
	}
	turnCtx, cancel := context.WithTimeout(ctx, min(settings.Timeout, incomingTurnLimit))
	defer cancel()
	turnCtx = withMatterBackground(turnCtx, profile, refs, validate)
	instructionInputs := make([]instructionInput, 0, len(inputs))
	for _, input := range inputs {
		source := input.Kind
		if source == "event" {
			source = "calendar"
		}
		instructionInputs = append(instructionInputs, instructionInput{source: source, text: input.Excerpt})
	}
	c.bindPersonalInstructions(turn, instructionInputs)
	instructionConversations := make([]int64, 0, len(conversations))
	for _, ref := range refs {
		if !slices.Contains(instructionConversations, ref.ConversationID) {
			instructionConversations = append(instructionConversations, ref.ConversationID)
		}
	}
	c.bindMuxAIConversationInstructions(turn, instructionConversations, muxAIConversationInstructionTarget{}, true)
	turnCtx = context.WithValue(turnCtx, matterNoticeAuthorityKey{}, matterNoticeAuthority{runID: batch.ID, writes: make(map[int64]matterNoticeWrite), validate: func(ctx context.Context, reader *store.Store) error {
		if err := reader.CheckIncomingBatch(ctx, batch, c.now().UnixMilli(), refs); err != nil {
			return err
		}
		return validateStore(ctx, reader)
	}})
	c.publishMuxAIBackgroundStatus(history.ConvID, turnID, muxai.StateWorking)
	defer c.publishMuxAIBackgroundStatus(history.ConvID, turnID, muxai.StateIdle)
	result := turn.Run(turnCtx)
	if result.Err == nil && result.Status == muxai.StatusCancelled {
		result.Err = context.Cause(turnCtx)
	}
	if !charged {
		return result.Err
	}
	cleanup, cancelCleanup := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	// A partial or missing receipt cannot refund a charged reservation. A provider can charge
	// for a request whose response disappeared before it reported the final usage.
	if used := result.Usage.InputTokens + result.Usage.OutputTokens; used > 0 && (result.Status == muxai.StatusCompleted || used > budget.Tokens) {
		if err := muxrules.NewSQLStore(c.Store.DB).SettleRun(cleanup, budget.Day, budget.Account, budget.Tokens, used); err != nil {
			c.log.Warn().Msg("Incoming Mux AI token settlement failed")
		}
	}
	if err := c.recordIncomingProviderResult(cleanup, profile, engine.route, result); err != nil {
		c.log.Warn().Msg("Incoming Mux AI provider cooldown could not be saved")
	}
	cancelCleanup()
	if result.Status == muxai.StatusCompleted {
		consumed := append(slices.Clone(refs), skipped...)
		queuedReplies := replyRegistry.queued
		if len(queuedReplies) > 0 && !c.incomingRepliesAllowed(ctx) {
			queuedReplies = nil
		}
		if err := finish(ctx, consumed, queuedReplies...); err != nil {
			result.Status, result.Err = muxai.StatusFailed, err
		} else {
			for _, reply := range queuedReplies {
				c.publish(map[string]any{"type": "replies.incoming_changed", "conversation_id": reply.Chat.ID})
			}
		}
	}
	return c.appendIncomingMuxAIReceipt(ctx, history, turnID, batch, refs, engine, result, session)
}

// incomingCheckedProvider guards every shared loop request and caps untrusted streamed data.
type incomingCheckedProvider struct {
	muxai.Provider
	before func(context.Context) error
}

func (p incomingCheckedProvider) Stream(ctx context.Context, req muxai.Request, emit func(muxai.Event)) error {
	if err := p.before(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var size, calls int
	var exceeded bool
	err := p.Provider.Stream(ctx, req, func(event muxai.Event) {
		size += len(event.Text) + len(event.Args)
		if event.Type == muxai.EventToolCall {
			calls++
		}
		if size > 32<<10 || calls > 8 {
			exceeded = true
			cancel()
		}
		if !exceeded {
			emit(event)
		}
	})
	if exceeded {
		return &muxai.ProviderError{Class: muxai.ErrBadRequest, Code: "incoming_output_limit", Message: "Incoming response exceeded its output limit"}
	}
	return err
}

type incomingMatterRegistry struct {
	*muxai.BrokerRegistry
	validate func(context.Context) error
}

func (r incomingMatterRegistry) Invoke(ctx context.Context, p muxai.Principal, tool string, args json.RawMessage, approval *muxai.ApprovalRef) (muxai.ToolResult, error) {
	if !slices.Contains(incomingMatterTools, tool) || approval != nil {
		return muxai.ToolResult{ErrorClass: string(toolbroker.ErrDenied)}, nil
	}
	if err := r.validate(ctx); err != nil {
		return muxai.ToolResult{}, err
	}
	return r.BrokerRegistry.Invoke(ctx, p, tool, args, nil)
}

func (c *Core) appendIncomingMuxAIReceipt(ctx context.Context, history *muxai.History, turnID string,
	batch store.AnalyzerBatch, refs []store.AnalyzerRef, engine analyzerProviderEngine, result muxai.Result, session *muxAIMemSession) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	items, err := session.Items(ctx)
	if err != nil {
		return err
	}
	profile := batch.Profile
	if _, err := c.activeAnalyzerProfile(ctx, profile); err == nil && !c.receiptPolicy().Incognito &&
		engine.checkRoute(ctx, c.reads, profile) == nil && c.recheckAnalyzerSources(ctx, profile, refs) == nil {
		if activity := incomingTurnActivity(items); len(activity) > 0 {
			if err := c.Store.AppendAnalyzerActivity(ctx, batch, store.AnalyzerActivity{TS: c.now().UnixMilli(),
				Phase: "incoming_output", Reason: incomingAuditKind, Incoming: activity}); err != nil {
				c.log.Warn().Msg("Incoming Mux AI display activity could not be kept")
			}
		}
	}
	var sources []toolbroker.Record
	seen := map[string]bool{}
	for _, it := range items {
		if it.Kind != muxai.KindToolResult || it.IsError {
			continue
		}
		switch it.Tool {
		case "mux.create_matter", "mux.update_matter", "mux.update_matter_tracking":
			for _, source := range it.ReceiptSources {
				if source.ProfileID != profile || source.LocalLink == "" || seen[source.LocalLink] {
					continue
				}
				seen[source.LocalLink] = true
				sources = append(sources, toolbroker.Record{Kind: source.Kind, ProfileID: profile, LocalLink: source.LocalLink})
			}
		}
	}
	view := muxAIIncomingResult{Card: "incoming_batch", TurnID: turnID, ProfileID: profile, InputCount: len(refs), Status: result.Status}
	text := "Reviewed incoming items"
	if result.Status != muxai.StatusCompleted {
		text = "Incoming processing did not finish"
		view.Reason = incomingTurnStopReason(result.Err)
		view.ProviderStatus = incomingProviderRejectionStatus(result.Err)
	} else if len(sources) > 0 {
		text = "Updated Matters from incoming items"
	}
	wire, err := json.Marshal(view)
	if err != nil {
		return err
	}
	return history.Append(ctx, muxai.Item{ID: turnID, Kind: muxai.KindCard, Trust: muxai.TrustHostCard, Hidden: true,
		Text: text, Result: wire, AccountID: engine.route.account.ID, Provider: engine.route.account.Label,
		Model: result.Model, ReceiptSources: sources})
}

func incomingTurnStopReason(err error) string {
	if reason, stopped := analyzerCancellationReason(err); stopped {
		return reason
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "inference_deadline"
	}
	var provider *muxai.ProviderError
	if errors.As(err, &provider) {
		switch provider.Class {
		case muxai.ErrAuth:
			return "provider_auth"
		case muxai.ErrUsageLimit:
			return "provider_usage_limit"
		case muxai.ErrContextLength:
			return "context_limit"
		case muxai.ErrNotEligible:
			return "provider_not_eligible"
		case muxai.ErrBadRequest:
			return incomingProviderRejectionReason(provider)
		case muxai.ErrUnavailable:
			return "provider_unavailable"
		}
	}
	return "provider_or_scope_stopped"
}

func incomingProviderRejectionReason(provider *muxai.ProviderError) string {
	switch provider.Code {
	case "incomplete":
		return "provider_incomplete_response"
	case "incoming_output_limit":
		return "output_limit"
	case "model_missing", "model_not_found":
		return "provider_model_unavailable"
	}
	// Keep only known field categories. Providers can put arbitrary text in Code and Param.
	switch {
	case provider.Param == "model":
		return "provider_rejected_model"
	case provider.Param == "tools" || strings.HasPrefix(provider.Param, "tools[") || strings.HasPrefix(provider.Param, "tools."):
		return "provider_rejected_tools"
	case provider.Param == "input" || provider.Param == "messages":
		return "provider_rejected_input"
	case provider.Param == "max_output_tokens" || provider.Param == "max_tokens" ||
		provider.Param == "response_format" || provider.Param == "parallel_tool_calls":
		return "provider_rejected_option"
	case provider.Status == 200:
		return "provider_rejected_stream"
	default:
		return "provider_rejected_request"
	}
}

func incomingProviderRejectionStatus(err error) int {
	var provider *muxai.ProviderError
	if errors.As(err, &provider) && provider.Class == muxai.ErrBadRequest && provider.Status >= 400 && provider.Status <= 499 {
		return provider.Status
	}
	return 0
}

func incomingTurnActivity(items []muxai.Item) []store.IncomingActivityItem {
	const maxItems = 24
	var out []store.IncomingActivityItem
	var readAdditionalContext bool
	for _, it := range items {
		if len(out) == maxItems {
			break
		}
		view := store.IncomingActivityItem{Kind: string(it.Kind)}
		switch it.Kind {
		case muxai.KindAssistant, muxai.KindReasoningSummary:
			// Later prose may reproduce Matter or Tracking context outside this receipt's input audit.
			if readAdditionalContext {
				continue
			}
			limit := 1200
			if it.Kind == muxai.KindReasoningSummary {
				limit = 400
			}
			text := []rune(strings.TrimSpace(it.Text))
			if len(text) == 0 {
				continue
			}
			view.Text = string(text[:min(len(text), limit)])
		case muxai.KindToolCall, muxai.KindToolResult:
			if !slices.Contains(incomingMatterTools, it.Tool) && it.Tool != incomingReplyTool {
				continue
			}
			if it.Kind == muxai.KindToolResult && !it.IsError {
				switch it.Tool {
				case "mux.search_matters", "mux.get_matters", "mux.find_matter_tracking":
					readAdditionalContext = true
				}
			}
			view.Tool, view.IsError = it.Tool, it.IsError
		default:
			continue
		}
		out = append(out, view)
	}
	return out
}

type muxAIIncomingInputView struct {
	Available  bool                         `json:"available"`
	InputCount int                          `json:"input_count,omitempty"`
	Reason     string                       `json:"reason,omitempty"`
	Evidence   []analyzerActivityEvidence   `json:"evidence"`
	Activity   []store.IncomingActivityItem `json:"activity,omitempty"`
}

type muxAIIncomingStatus struct {
	analyzerStatus
	Running       bool   `json:"running"`
	CanRunNow     bool   `json:"can_run_now"`
	Pending       int    `json:"pending"`
	WaitingReason string `json:"waiting_reason"`
}

func (c *Core) handleMuxAIIncoming(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	params, err := parse[struct {
		analyzerReadbackParams
		TurnID string `json:"turn_id"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if params.Profile == "" {
		return nil, errors.New("provide the active profile")
	}
	profile, err := c.activeAnalyzerProfile(ctx, params.Profile)
	if err != nil {
		return nil, err
	}
	switch method {
	case "muxai.incoming.input":
		return c.muxAIIncomingInput(ctx, profile, params.TurnID)
	case "muxai.incoming.run_now":
		reason, err := c.runAnalyzerNow(ctx, profile)
		return map[string]string{"reason": reason}, err
	case "muxai.incoming.set_enabled":
		if err := c.setAnalyzerEnabled(ctx, profile, params.analyzerReadbackParams); err != nil {
			return nil, err
		}
		c.cancelAnalyzerOpportunity("analyzer_access_changed")
		c.publishNextTimer()
		c.publish(map[string]any{"type": "analyzer.changed", "profile_id": profile, "access_changed": true})
	}
	status, err := c.analyzerStatus(ctx, profile)
	if err != nil {
		return nil, err
	}
	out := muxAIIncomingStatus{analyzerStatus: status, WaitingReason: status.Reason}
	if status.Reason == "incognito" {
		return out, nil
	}
	running := c.analyzerWorking.Load()
	out.Running = running != nil && running.profile == profile
	queue, err := c.reads.AnalyzerQueue(ctx, profile)
	if err != nil {
		return nil, err
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return nil, err
	}
	for _, ref := range queue.Refs {
		it, err := analyzerCurrentItem(ctx, c.reads, profile, members, ref)
		if err != nil {
			return nil, err
		}
		if !incomingSourceExcluded(it) {
			out.Pending++
		}
	}
	when := c.now().In(c.location())
	manualWindow, manualBlock, err := c.analyzerWindow(ctx, profile, when, true)
	if err != nil {
		return nil, err
	}
	automaticWindow, _, err := c.analyzerWindow(ctx, profile, when, false)
	if err != nil {
		return nil, err
	}
	now := when.UnixMilli()
	manualEligible := c.analyzerHostReasonFor(true) == "eligible"
	out.CanRunNow = running == nil && out.Pending > 0 && manualEligible && manualBlock == "" && manualWindow != 0 && manualWindow <= now
	switch {
	case out.Running:
		out.WaitingReason = "running"
	case status.Enabled && manualBlock != "" && (status.Reason == "eligible" || status.Reason == manualBlock):
		out.WaitingReason = manualBlock
	case status.Reason == "eligible" && out.Pending == 0:
		out.WaitingReason = "queue_empty"
	case status.Reason == "eligible" && automaticWindow > now:
		out.WaitingReason = "debouncing"
	case status.Reason == "eligible":
		out.WaitingReason = "ready"
	}
	return out, c.checkCompareProfile(ctx, profile)
}

func (c *Core) muxAIIncomingInput(ctx context.Context, profile, turnID string) (muxAIIncomingInputView, error) {
	out := muxAIIncomingInputView{Reason: "run_unavailable", Evidence: []analyzerActivityEvidence{}}
	id, err := strconv.ParseInt(strings.TrimPrefix(turnID, incomingTurnPrefix), 10, 64)
	if err != nil || id <= 0 || fmt.Sprintf("%s%d", incomingTurnPrefix, id) != turnID || c.receiptPolicy().Incognito {
		return out, nil
	}
	if err := c.checkCompareProfile(ctx, profile); err != nil {
		return out, err
	}
	card, err := c.reads.ItemByNativeID(ctx, muxai.ConversationNativeID+"/"+turnID)
	if err != nil {
		return out, err
	}
	if card == nil || card.AccountID != muxai.HostAccountID || card.Kind != muxai.StoreKindCard || card.RelationType != "" || card.Redacted {
		return out, nil
	}
	var payload struct {
		Item muxai.Item `json:"muxai"`
	}
	var receipt muxAIIncomingResult
	if json.Unmarshal(card.Payload, &payload) != nil || payload.Item.Kind != muxai.KindCard || payload.Item.ID != turnID ||
		json.Unmarshal(payload.Item.Result, &receipt) != nil || receipt.Card != "incoming_batch" || receipt.TurnID != turnID ||
		receipt.ProfileID != profile || receipt.InputCount <= 0 || receipt.InputCount > store.IncomingBatchInputLimit {
		return out, nil
	}
	hidden := out
	out.InputCount = receipt.InputCount
	out.Reason = "audit_not_retained"
	audit, err := c.reads.IncomingInputAudit(ctx, profile, id)
	if err != nil {
		return hidden, err
	}
	history, err := c.reads.AnalyzerActivity(ctx, profile)
	if err != nil {
		return hidden, err
	}
	if audit == nil {
		for _, entry := range history {
			if entry.RunID == id && entry.Phase == "model_started" && entry.Reason == incomingAuditKind &&
				entry.Prompt != nil && entry.Prompt.Template == incomingAuditKind {
				audit = &store.IncomingInputAudit{Refs: entry.Refs, Candidates: entry.Prompt.Candidates}
				break
			}
		}
	}
	if audit != nil && len(audit.Refs) == receipt.InputCount && len(audit.Candidates) == receipt.InputCount {
		if err := c.readIncomingEvidence(ctx, profile, audit, &out); err != nil {
			return hidden, err
		}
	}
	if out.Available {
		for _, output := range history {
			if output.RunID == id && output.Phase == "incoming_output" && output.Reason == incomingAuditKind {
				out.Activity = output.Incoming
			}
		}
	}
	currentCard, err := c.reads.AnalyzerUnredactedItem(ctx, card.ID)
	if err != nil || currentCard == nil || c.receiptPolicy().Incognito {
		return hidden, err
	}
	if err := c.checkCompareProfile(ctx, profile); err != nil {
		return hidden, err
	}
	return out, nil
}

func (c *Core) readIncomingEvidence(ctx context.Context, profile string, audit *store.IncomingInputAudit, out *muxAIIncomingInputView) error {
	seen := make(map[int64]bool, len(audit.Refs))
	for i, ref := range audit.Refs {
		candidate := audit.Candidates[i]
		if ref.ItemID <= 0 || ref.ConversationID <= 0 || ref.Fingerprint == "" || seen[ref.ItemID] ||
			candidate.Ref != ref.ItemID || candidate.ExcerptRunes <= 0 || candidate.ExcerptRunes > incomingExcerptMax {
			return nil
		}
		seen[ref.ItemID] = true
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return err
	}
	var shown []store.AnalyzerRef
	out.Reason = "sources_unavailable"
	for i, ref := range audit.Refs {
		item, err := analyzerCurrentItem(ctx, c.reads, profile, members, ref)
		if err != nil {
			return err
		}
		if incomingSourceExcluded(item) {
			continue
		}
		evidence, err := c.followupEvidence(ctx, members, profile, store.InboxFollowupSource{
			ItemID: item.ID, ConversationID: item.ConversationID,
		}, false)
		if errors.Is(err, errInboxFollowupSource) {
			continue
		}
		if err != nil {
			return err
		}
		if evidence.Link == "" || evidence.ItemID != item.ID || evidence.ConversationID != item.ConversationID {
			continue
		}
		out.Evidence = append(out.Evidence, analyzerActivityEvidence{inboxFollowupEvidence: evidence,
			Preview: c.incomingPreview(item, audit.Candidates[i].ExcerptRunes)})
		shown = append(shown, ref)
	}
	if err := c.recheckAnalyzerSources(ctx, profile, shown); err != nil {
		if _, stopped := analyzerCancellationReason(err); !stopped {
			return err
		}
		out.Evidence = []analyzerActivityEvidence{}
		return nil
	}
	switch len(shown) {
	case len(audit.Refs):
		out.Available = true
		out.Reason = ""
	case 0:
	default:
		out.Reason = "partial_sources"
	}
	return nil
}
