package muxai

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"

	"most/core/prompts"
	"most/core/toolbroker"
)

// Session is the host-owned conversation state. The loop reloads it before every model call, so
// the Store stays the source of truth.
type Session interface {
	Items(ctx context.Context) ([]Item, error)
	Append(ctx context.Context, it Item) error
}

// Approval is a pending single-use approval, bound to the turn, the call, the argument hash, the
// account, the grant epoch and an expiry.
type Approval struct {
	ID        string          `json:"id"`
	TurnID    string          `json:"turn_id"`
	CallID    string          `json:"call_id"`
	Tool      string          `json:"tool"`
	Action    string          `json:"action"`
	Args      json.RawMessage `json:"args"`
	ArgsHash  string          `json:"args_hash"`
	Account   string          `json:"account"`
	Profile   string          `json:"profile"`
	Epoch     int64           `json:"epoch"`
	ExpiresAt time.Time       `json:"expires_at"`
	// Device approvals are decided on the device tool's own native card, which mints the ref
	// itself; the host passes it back in ExternalRef.
	Device      bool   `json:"device,omitempty"`
	ExternalRef string `json:"-"`
	// Proposal is the registry's reviewable proposal, when the registry creates one.
	Proposal *Proposal `json:"proposal,omitempty"`
}

// Decision is the user's answer on an approval card.
type Decision string

const (
	Approve Decision = "approve"
	Decline Decision = "decline"
)

// Status is how a turn run ended.
type Status string

const (
	StatusCompleted Status = "completed"
	StatusAwaiting  Status = "awaiting_approval"
	StatusCancelled Status = "cancelled"
	StatusFailed    Status = "failed"
	StatusCapped    Status = "capped"
)

// Hooks receive streaming events for the UI. All are optional.
type Hooks struct {
	// OnDelta is the next text of the reply that will be stored under history ID itemID.
	OnDelta            func(itemID, text string)
	OnReasoningSummary func(itemID, text string)
	OnModelResponse    func()
	// OnStatus is each change of the turn's live state; Run and Resume end with StateIdle, or
	// StateApproval when the turn waits for an approval.
	OnStatus     func(s TurnStatus)
	OnToolCall   func(it Item)
	OnToolResult func(it Item)
	OnApproval   func(a Approval)
	// OnUnrequested reports a call refused because the user's words did not ask for it: the
	// tool, the action it needed and the actions the turn's intent has. No message text.
	OnUnrequested func(tool, action string, intent []string)
}

// Turn configures one turn.
type Turn struct {
	Principal    Principal
	Provider     Provider
	Model        string
	ContextLimit int // tokens; 0 = 128k
	MaxOutput    int
	MaxCalls     int // model calls per run, at most InteractiveMaxCalls; 0 = 20 (3 for a background turn)
	MaxTokens    int // total tokens per run; 0 = unlimited
	Instructions string
	// PreserveContext keeps scoped transient evidence intact and prevents compaction model calls.
	PreserveContext bool
	// ContextItems returns transient, authorized quoted context for the next request.
	ContextItems  func(context.Context) ([]Item, error)
	ValidateScope func(context.Context) error
	// ReadOnlyInputID is the one quoted submission selected for this read-only turn.
	ReadOnlyInputID string
	Registries      Registries
	Session         Session
	Hooks           Hooks
	// Eligible reports whether an item may go to this account's model under its egress policy.
	// Nil allows every non-hidden item.
	Eligible func(Item) bool
	// Estimator calibrates payload estimates; shared across turns of a conversation.
	Estimator *Estimator
	// LoadAttachment reads an attached file for a request. Nil sends every attached file as
	// unreadable; locations need no loading.
	LoadAttachment AttachmentLoader
	// ApprovalTTL bounds a pending approval. 0 = 10 minutes.
	ApprovalTTL time.Duration
	Now         func() time.Time
	// Zone is the device's time zone. When set, every model call's instructions end with the
	// current local date and time (NowLine), computed fresh for that call and never stored.
	Zone func() *time.Location

	// replyID is the history ID the next reply text is stored under. It is named before the
	// text streams, so the app keys the streaming bubble and the stored item alike, and it
	// survives a wait for approval.
	replyID string
	// refusedActions tracks the user notices already written for this turn, including after Resume.
	refusedActions map[string]bool
	// One-time notification text is needed only while this turn runs or waits for its approval.
	matterNoticeArgs map[string]json.RawMessage
}

const NotifyMatterTool = "mux.notify_matter"

// nextReplyID is the history ID the next reply text is stored under.
func (t *Turn) nextReplyID() string {
	if t.replyID == "" {
		t.replyID = newID("msg_")
	}
	return t.replyID
}

func (t *Turn) status(state, tool string, args []byte) {
	if t.Hooks.OnStatus == nil {
		return
	}
	if tool == NotifyMatterTool {
		args = nil
	}
	id := ""
	if state != StateIdle {
		// An idle turn has no next reply.
		id = t.nextReplyID()
	}
	t.Hooks.OnStatus(TurnStatus{State: state, ItemID: id, Tool: tool, Args: args})
}

// finish reports the turn's last state: waiting for an approval, or idle.
func (t *Turn) finish(r Result) Result {
	if r.Status == StatusAwaiting {
		t.status(StateApproval, "", nil)
	} else {
		t.status(StateIdle, "", nil)
	}
	return r
}

// Result is the outcome of Run or Resume.
type Result struct {
	Status   Status
	Pending  *Approval
	Usage    Usage
	Calls    int
	Err      error
	Provider string
	Model    string
}

const defaultContextLimit = 128000

func (t *Turn) now() time.Time {
	if t.Now != nil {
		return t.Now()
	}
	return time.Now()
}

// instructions are the host instructions for one model call: the turn's own, then the current
// local date and time when the host gave a zone.
func (t *Turn) instructions() string {
	if t.Zone == nil {
		return t.Instructions
	}
	data := clockBindings(t.now(), t.Zone())
	data["instructions"] = t.Instructions
	return prompts.MustRender("muxai/clock/request.mustache", data)
}

// NowLine names the current local date, weekday, time and zone with its UTC offset, for example
// "Now: Thursday, 2026-12-03 08:00 (America/Toronto, UTC-05:00)." It is host-written and goes in
// the instructions, never in a user item, so it cannot widen a turn's intent.
func NowLine(now time.Time, loc *time.Location) string {
	return prompts.MustRender("muxai/clock/includes/clock-only.mustache", clockBindings(now, loc))
}

func clockBindings(now time.Time, loc *time.Location) map[string]any {
	if loc == nil {
		loc = time.UTC
	}
	n := now.In(loc)
	return map[string]any{"weekday": n.Weekday().String(), "local_time": n.Format("2006-01-02 15:04"),
		"zone": loc.String(), "offset": n.Format("-07:00")}
}

// InteractiveMaxCalls and InteractiveTimeout bound one interactive reply. No background run goes
// past them, whatever the Background AI setting (mux-ai.md "Background AI setting").
const (
	InteractiveMaxCalls = 20
	InteractiveTimeout  = 10 * time.Minute
)

func (t *Turn) maxCalls() int {
	switch {
	case t.MaxCalls > 0:
		return min(t.MaxCalls, InteractiveMaxCalls)
	case t.Principal.Background:
		return 3
	default:
		// Searching takes several broadening steps before an answer.
		return InteractiveMaxCalls
	}
}

func newID(prefix string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// Run starts a turn after the host has appended the trusted user item to the session.
func (t *Turn) Run(ctx context.Context) Result {
	t.refusedActions = nil
	return t.finish(t.loop(ctx, nil))
}

// Resume continues a turn after the user decided on its pending approval. The host passes the
// stored approval and the decision; a binding mismatch, expiry or revocation resolves the call
// without a side effect.
func (t *Turn) Resume(ctx context.Context, a Approval, d Decision) Result {
	return t.finish(t.loop(ctx, &resumeState{approval: a, decision: d}))
}

type resumeState struct {
	approval Approval
	decision Decision
}

// loopState is the per-run in-memory overlay: restricted results the model may see for the rest
// of this run, keyed by call ID.
type loopState struct {
	restricted map[string]json.RawMessage
	usage      Usage
	calls      int
	provider   string
	model      string
}

func (t *Turn) loop(ctx context.Context, rs *resumeState) Result {
	st := &loopState{restricted: map[string]json.RawMessage{}}
	res := func(s Status, err error, pending *Approval) Result {
		return Result{Status: s, Err: err, Pending: pending, Usage: st.usage, Calls: st.calls,
			Provider: st.provider, Model: st.model}
	}
	if strings.TrimSpace(t.Model) == "" {
		// A provider answers an empty model with a bare 400; say what is missing instead.
		return res(StatusFailed, &ProviderError{Class: ErrBadRequest, Code: "model_missing",
			Message: "No model is chosen for this mux assistant account. Choose one in its settings."}, nil)
	}
	if t.Estimator == nil {
		t.Estimator = &Estimator{}
	}
	var byName map[string]ToolDescriptor
	var owners map[string]Registry
	var tools []ToolDescriptor
	var wire []ToolSpec
	var reasonTools map[string]bool
	refreshTools := func() error {
		descs, currentOwners, err := t.Registries.List(ctx, t.Principal)
		if err != nil {
			return err
		}
		owners = currentOwners
		byName = make(map[string]ToolDescriptor, len(descs))
		for _, d := range descs {
			byName[d.Name] = d
		}
		tools = offered(descs, t.Principal)
		wire, reasonTools = wireTools(tools)
		return nil
	}
	if err := refreshTools(); err != nil {
		return res(StatusFailed, err, nil)
	}

	if t.ValidateScope != nil {
		if err := t.ValidateScope(ctx); err != nil {
			return res(StatusFailed, err, nil)
		}
	}
	if rs != nil {
		err := t.resolveApproval(ctx, st, rs, byName, owners)
		if ctx.Err() != nil {
			return t.cancelled(st)
		}
		if err != nil {
			return res(StatusFailed, err, nil)
		}
		// Only approval resumption can continue the remaining calls in the same response.
		if p, err := t.runOpenCalls(ctx, st, byName, owners); err != nil || p != nil {
			if err != nil && (errors.Is(err, context.Canceled) || ctx.Err() != nil) {
				return t.cancelled(st)
			}
			if p != nil {
				return res(StatusAwaiting, nil, p)
			}
			return res(StatusFailed, err, nil)
		}
	}

	ctxRetries := 0
	emptyRetries := 0
	for {
		if st.calls >= t.maxCalls() {
			return res(StatusCapped, errors.New(prompts.MustRender("tool-runtime/responses/turn-call-limit.mustache", map[string]any{"limit": t.maxCalls()})), nil)
		}
		if t.MaxTokens > 0 && st.usage.InputTokens+st.usage.OutputTokens >= t.MaxTokens {
			return res(StatusCapped, errors.New(prompts.MustRender("tool-runtime/responses/turn-token-limit.mustache", nil)), nil)
		}
		if st.calls > 0 {
			if err := refreshTools(); err != nil {
				return res(StatusFailed, err, nil)
			}
		}
		items, err := t.Session.Items(ctx)
		if err != nil {
			return res(StatusFailed, err, nil)
		}
		if t.ValidateScope != nil {
			if err := t.ValidateScope(ctx); err != nil {
				return res(StatusFailed, err, nil)
			}
		}
		payload, err := t.payload(ctx, st, items, tools, false)
		if err != nil {
			if ctx.Err() != nil {
				return t.cancelled(st)
			}
			return res(StatusFailed, err, nil)
		}
		if t.Principal.ReadOnly && t.ReadOnlyInputID != "" {
			for i, item := range payload {
				if t.readOnlySubmission(item) {
					payload = append([]Item(nil), payload...)
					payload[i].Trust = TrustUserInstruction
					break
				}
			}
		}
		if t.ContextItems != nil {
			contextItems, err := t.ContextItems(ctx)
			if err != nil {
				return res(StatusFailed, err, nil)
			}
			payload = append(contextItems, payload...)
		}
		payload = prepareAttachments(ctx, t.Provider, payload, t.LoadAttachment)
		instructions := t.instructions()
		req := Request{Instructions: instructions, Items: payload, Tools: wire,
			Model: t.Model, MaxOutput: t.MaxOutput, ReasoningSummary: t.Hooks.OnReasoningSummary != nil}
		var text []byte
		var calls []Event
		var done Event
		st.calls++
		replyID := t.nextReplyID()
		summaryID := replyID + "_reasoning"
		var summary string
		clearSummary := func() {
			if summary != "" {
				t.Hooks.OnReasoningSummary(summaryID, "")
			}
		}
		t.status(StateThinking, "", nil)
		err = t.Provider.Stream(ctx, req, func(ev Event) {
			switch ev.Type {
			case EventTextDelta:
				if len(text) == 0 && ev.Text != "" {
					t.status(StateTyping, "", nil)
				}
				text = append(text, ev.Text...)
				if t.Hooks.OnDelta != nil {
					t.Hooks.OnDelta(replyID, ev.Text)
				}
			case EventReasoningSummary:
				if req.ReasoningSummary {
					summary = ev.Text
					t.Hooks.OnReasoningSummary(summaryID, summary)
				}
			case EventToolCall:
				calls = append(calls, ev)
			case EventDone:
				done = ev
			}
		})
		if err != nil {
			clearSummary()
			if ctx.Err() != nil {
				if len(text) > 0 {
					_ = t.appendAssistant(context.WithoutCancel(ctx), string(text), Event{}, true)
				}
				return t.cancelled(st)
			}
			if !t.PreserveContext && IsClass(err, ErrContextLength) && ctxRetries < 2 {
				ctxRetries++
				if _, cerr := t.payload(ctx, st, items, tools, true); cerr != nil {
					return res(StatusFailed, cerr, nil)
				}
				continue
			}
			return res(StatusFailed, err, nil)
		}
		if t.Hooks.OnModelResponse != nil {
			t.Hooks.OnModelResponse()
		}
		st.usage.add(done.Usage)
		t.Estimator.Observe(estimateBytes(instructions, payload, tools), done.Usage.InputTokens)
		st.provider = t.Provider.Name()
		st.model = done.Model
		if len(text) == 0 && len(calls) == 0 {
			clearSummary()
			if emptyRetries < 1 {
				emptyRetries++
				continue
			}
			return res(StatusFailed, errors.New(prompts.MustRender("tool-runtime/responses/empty-model-reply.mustache", nil)), nil)
		}
		if summary != "" {
			it := Item{ID: summaryID, Kind: KindReasoningSummary, Trust: TrustModelOutput,
				Text: summary, AccountID: t.Principal.Account, Provider: t.Provider.Name(), Model: done.Model}
			if err := t.Session.Append(ctx, it); err != nil {
				clearSummary()
				return res(StatusFailed, err, nil)
			}
			// A tool-only call still owns this summary and must not reuse its ID on the next call.
			if len(text) == 0 {
				t.replyID = ""
			}
		}
		if len(text) > 0 {
			if err := t.appendAssistant(ctx, string(text), done, false); err != nil {
				return res(StatusFailed, err, nil)
			}
		}
		if len(calls) == 0 {
			return res(StatusCompleted, nil, nil)
		}
		// Some servers number calls from the start in every response. A result is matched to its call
		// by ID, so a repeated one would look answered already and its call would never run.
		used := map[string]bool{"": true}
		for _, it := range items {
			if it.Kind == KindToolCall {
				used[it.CallID] = true
			}
		}
		for i, c := range calls {
			args, reason := c.Args, ""
			descriptor, known := byName[c.Tool]
			reasonSupported, offered := reasonTools[c.Tool]
			if known && !offered {
				_, reasonSupported = toolReasonSchema(descriptor.Schema)
			}
			if !toolArgumentsObject(args) {
				// Store a valid JSON marker so bad wire syntax can get a tool result.
				args = json.RawMessage("null")
			} else if !known || reasonSupported {
				args, reason = splitToolReason(args)
			}
			it := Item{ID: newID("call_"), Kind: KindToolCall, Trust: TrustModelOutput, CallID: c.CallID,
				Tool: c.Tool, Args: args, Reason: reason, AccountID: t.Principal.Account, Provider: t.Provider.Name(),
				Model: done.Model, ModelWithheld: done.Model == ""}
			if i == 0 && len(text) == 0 {
				// A call that wrote no reply keeps its usage on its first tool call.
				it.Usage = usageOf(done)
			}
			if used[it.CallID] {
				it.CallID = newID("c_")
			}
			used[it.CallID] = true
			if it.Tool == NotifyMatterTool {
				if t.matterNoticeArgs == nil {
					t.matterNoticeArgs = make(map[string]json.RawMessage)
				}
				t.matterNoticeArgs[it.ID] = args
				it.Args, it.Reason = json.RawMessage("{}"), ""
			}
			if err := t.Session.Append(ctx, it); err != nil {
				return res(StatusFailed, err, nil)
			}
			if t.Hooks.OnToolCall != nil {
				t.Hooks.OnToolCall(it)
			}
		}
		p, err := t.runOpenCalls(ctx, st, byName, owners)
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			return t.cancelled(st)
		}
		if err != nil {
			return res(StatusFailed, err, nil)
		}
		if p != nil {
			return res(StatusAwaiting, nil, p)
		}
	}
}

func wireTools(ds []ToolDescriptor) ([]ToolSpec, map[string]bool) {
	out := make([]ToolSpec, 0, len(ds))
	reasonTools := make(map[string]bool, len(ds))
	for _, d := range ds {
		schema, reason := toolReasonSchema(d.Schema)
		reasonTools[d.Name] = reason
		out = append(out, ToolSpec{Name: wireName(d.Name), Description: d.Description, Parameters: schema})
	}
	return out, reasonTools
}

func (t *Turn) appendAssistant(ctx context.Context, text string, done Event, partial bool) error {
	id := t.nextReplyID()
	// The next reply text, after this one's tool calls, gets a new ID.
	t.replyID = ""
	it := Item{ID: id, Kind: KindAssistant, Trust: TrustModelOutput, Text: text,
		AccountID: t.Principal.Account, Provider: t.Provider.Name(), Model: done.Model,
		ModelWithheld: done.Model == "", Usage: usageOf(done)}
	if partial {
		it.Text = prompts.MustRender("tool-runtime/responses/cancelled-assistant.mustache", map[string]any{"text": it.Text})
	}
	return t.Session.Append(ctx, it)
}

// usageOf is a model call's reported usage, or nil when the provider reported none.
func usageOf(done Event) *Usage {
	if !done.Usage.reported() {
		return nil
	}
	u := done.Usage.withTotal()
	return &u
}

// cancelled writes a synthetic result for every call that has none, so the next turn's payload
// is well-formed and no call is left to run later.
func (t *Turn) cancelled(st *loopState) Result {
	ctx := context.Background()
	items, err := t.Session.Items(ctx)
	if err == nil {
		for _, c := range openCalls(items) {
			_ = t.Session.Append(ctx, syntheticResult(c, "stopped-before-result", nil))
		}
	}
	return Result{Status: StatusCancelled, Usage: st.usage, Calls: st.calls, Provider: st.provider, Model: st.model}
}

func syntheticResult(call Item, template string, values map[string]any) Item {
	b := prompts.MustJSON("tool-runtime/responses/"+template+".mustache", values)
	return Item{ID: newID("res_"), Kind: KindToolResult, Trust: TrustUntrustedData, CallID: call.CallID,
		Tool: call.Tool, Result: b, IsError: true, Synthetic: true}
}

// openCalls returns tool calls in history order that have no result yet.
func openCalls(items []Item) []Item {
	answered := map[string]bool{}
	for _, it := range items {
		if it.Kind == KindToolResult {
			answered[it.CallID] = true
		}
	}
	var open []Item
	for _, it := range items {
		if it.Kind == KindToolCall && !answered[it.CallID] {
			open = append(open, it)
		}
	}
	return open
}

// MaxConcurrentReads bounds the reads of one model response that run at once.
const MaxConcurrentReads = 4

// runOpenCalls executes open calls in order. A run of consecutive plain reads executes
// concurrently and stores its results in call order. A call that needs approval stops the run and
// returns its pending approval; later calls stay open until the run resumes.
func (t *Turn) runOpenCalls(ctx context.Context, st *loopState, byName map[string]ToolDescriptor,
	owners map[string]Registry) (*Approval, error) {
	items, err := t.Session.Items(ctx)
	if err != nil {
		return nil, err
	}
	open := openCalls(items)
	concurrent := func(c Item) bool {
		d, ok := byName[c.Tool]
		return ok && owners[c.Tool] != nil && d.ConcurrentRead() && toolArgumentsObject(c.Args)
	}
	for i := 0; i < len(open); i++ {
		call := open[i]
		if call.Tool == NotifyMatterTool {
			call.Args = t.matterNoticeArgs[call.ID]
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if concurrent(call) {
			j := i + 1
			for j < len(open) && concurrent(open[j]) {
				j++
			}
			if j-i > 1 {
				p, err := t.runReads(ctx, st, open[i:j], byName, owners)
				if err != nil || p != nil {
					return p, err
				}
				i = j - 1
				continue
			}
		}
		d, ok := byName[call.Tool]
		reg := owners[call.Tool]
		switch {
		case !toolArgumentsObject(call.Args):
			if err := t.storeResult(ctx, st, call, ToolResult{ErrorClass: string(toolbroker.ErrInvalidArgument)}); err != nil {
				return nil, err
			}
			continue
		case !ok || reg == nil:
			template := "tool-not-found"
			if t.Principal.ReadOnly {
				template = "read-only-scope"
			}
			if err := t.Session.Append(ctx, syntheticResult(call, template, nil)); err != nil {
				return nil, err
			}
			continue
		case t.Principal.Background && (d.Device || (d.Class != ClassRead && !d.AutoApproved)):
			if err := t.Session.Append(ctx, syntheticResult(call, "background-not-permitted", nil)); err != nil {
				return nil, err
			}
			continue
		case d.NeedsApproval() && !t.Principal.Intent.Allows(d.Action):
			if err := t.refuseUnrequested(ctx, call, d); err != nil {
				return nil, err
			}
			continue
		case d.NeedsApproval() && !d.AutoApproved && !d.approvalFromCall:
			a := Approval{ID: newID("apr_"), TurnID: t.Principal.TurnID, CallID: call.CallID, Tool: call.Tool,
				Action: d.Action, Args: call.Args, ArgsHash: ArgsHash(call.Args), Account: t.Principal.Account,
				Profile: t.Principal.Profile, Epoch: t.Principal.Epoch, ExpiresAt: t.now().Add(t.approvalTTL()),
				Device: d.Device}
			if pr, ok := reg.(Proposer); ok {
				prop, err := pr.Propose(ctx, t.Principal, call.Tool, call.Args)
				if err != nil {
					var values map[string]any
					var te *toolbroker.Error
					if errors.As(err, &te) && te.Class == toolbroker.ErrInvalidArgument && te.Message != "" {
						// The host's own words about the arguments, so the model can fix the call or
						// ask the user (mux.send_feedback lists the accounts that can send). They reach
						// the model, so invalid_argument messages must be host-written and never carry
						// third-party content; the text is still flattened to one line and capped.
						values = map[string]any{"with_detail": true, "detail": hostErrorText(te.Message)}
					}
					if err := t.Session.Append(ctx, reviewCreationFailure(call, errorClassOf(err), values)); err != nil {
						return nil, err
					}
					continue
				}
				a.Proposal = &prop
			}
			if t.Hooks.OnApproval != nil {
				t.Hooks.OnApproval(a)
			}
			return &a, nil
		}
		t.status(StateTool, call.Tool, call.Args)
		r, err := reg.Invoke(ctx, t.Principal, call.Tool, call.Args, nil)
		if err != nil {
			r = ToolResult{ErrorClass: "temporarily_unavailable"}
			if ctx.Err() != nil {
				if d.Class == ClassRead {
					return nil, ctx.Err()
				}
				r = ToolResult{ErrorClass: "unknown_outcome"}
			}
		}
		if r.Pending != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if p, err := t.pending(ctx, call, d, reg, r); err != nil || p != nil {
				return p, err
			}
			continue
		}
		if r.MissingIntent != "" {
			d.Action = string(r.MissingIntent)
			if err := t.refuseUnrequested(ctx, call, d); err != nil {
				return nil, err
			}
			continue
		}
		if d.approvalFromCall && d.NeedsApproval() && !d.AutoApproved &&
			r.ErrorClass == string(toolbroker.ErrInvalidArgument) && r.ErrorMessage != "" {
			// Keep the broker's bounded argument guidance for a call that needed a review.
			values := map[string]any{"with_detail": true, "detail": hostErrorText(r.ErrorMessage)}
			if err := t.Session.Append(ctx, reviewCreationFailure(call, r.ErrorClass, values)); err != nil {
				return nil, err
			}
			continue
		}
		if err := t.storeInvocationResult(ctx, st, call, d, r); err != nil {
			return nil, err
		}
	}
	return nil, ctx.Err()
}

// refuseUnrequested records each protocol result and shows one notice for a refused action.
func (t *Turn) refuseUnrequested(ctx context.Context, call Item, d ToolDescriptor) error {
	notice := unrequestedActionNotice(d, t.Principal.Intent)
	message := prompts.MustRender("tool-runtime/responses/request-not-recognized.mustache", map[string]any{"notice": notice})
	if err := t.Session.Append(ctx, syntheticResult(call, "status-message", map[string]any{
		"status": "request_not_recognized", "message": message,
	})); err != nil {
		return err
	}
	if t.Hooks.OnUnrequested != nil {
		t.Hooks.OnUnrequested(call.Tool, d.Action, t.Principal.Intent.Keys())
	}
	key := d.Action
	if key == "" {
		key = call.Tool
	}
	if t.refusedActions[key] {
		return nil
	}
	note := Item{ID: newID("note_"), Kind: KindCard, Trust: TrustHostCard, Text: notice}
	note.Result, _ = json.Marshal(map[string]string{"card": "unrequested", "tool": call.Tool})
	if err := t.Session.Append(ctx, note); err != nil {
		return err
	}
	if t.refusedActions == nil {
		t.refusedActions = make(map[string]bool)
	}
	t.refusedActions[key] = true
	return nil
}

// pending handles a call the registry answered with a proposal. An interactive turn shows the
// review card whether it came from the exact action group or a safety rule. A background turn
// records that nothing was done. A nil approval means the call has its result.
func (t *Turn) pending(ctx context.Context, call Item, d ToolDescriptor, reg Registry, r ToolResult) (*Approval, error) {
	pr, _ := reg.(Proposer)
	if t.Principal.Background || pr == nil {
		if pr != nil {
			_ = pr.Decline(r.Pending.ID)
		}
		return nil, t.Session.Append(ctx, syntheticResult(call, "review-required", nil))
	}
	a := Approval{ID: newID("apr_"), TurnID: t.Principal.TurnID, CallID: call.CallID, Tool: call.Tool,
		Action: d.Action, Args: call.Args, ArgsHash: ArgsHash(call.Args), Account: t.Principal.Account,
		Profile: t.Principal.Profile, Epoch: t.Principal.Epoch, ExpiresAt: t.now().Add(t.approvalTTL()),
		Device: d.Device, Proposal: r.Pending}
	if t.Hooks.OnApproval != nil {
		t.Hooks.OnApproval(a)
	}
	return &a, nil
}

// runReads runs plain reads concurrently, at most MaxConcurrentReads at a time, then stores their
// results one by one in call order, so the Session and the loop state are only touched here. A
// cancelled turn stores nothing: the caller gives every open call its cancelled result.
func (t *Turn) runReads(ctx context.Context, st *loopState, calls []Item, byName map[string]ToolDescriptor,
	owners map[string]Registry) (*Approval, error) {
	// One status for the batch: the first read's label, never its arguments.
	t.status(StateTool, calls[0].Tool, nil)
	results := make([]ToolResult, len(calls))
	errs := make([]error, len(calls))
	sem := make(chan struct{}, MaxConcurrentReads)
	var wg sync.WaitGroup
	for k, call := range calls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				errs[k] = ctx.Err()
				return
			}
			defer func() { <-sem }()
			results[k], errs[k] = owners[call.Tool].Invoke(ctx, t.Principal, call.Tool, call.Args, nil)
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for k, call := range calls {
		r := results[k]
		if errs[k] != nil {
			r = ToolResult{ErrorClass: "temporarily_unavailable"}
		}
		if r.Pending != nil {
			// A read the user's settings send to a card. The reads after it stay open and run
			// again when the turn resumes; reads change nothing.
			if p, err := t.pending(ctx, call, byName[call.Tool], owners[call.Tool], r); err != nil || p != nil {
				for j := k + 1; j < len(calls); j++ {
					if later := results[j].Pending; later != nil {
						if pr, ok := owners[calls[j].Tool].(Proposer); ok {
							_ = pr.Decline(later.ID)
						}
					}
				}
				return p, err
			}
			continue
		}
		if err := t.storeResult(ctx, st, call, r); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

func (t *Turn) approvalTTL() time.Duration {
	if t.ApprovalTTL > 0 {
		return t.ApprovalTTL
	}
	return 10 * time.Minute
}

// Preserve the result of an already invoked write even if Stop cancelled its execution context.
func (t *Turn) storeInvocationResult(ctx context.Context, st *loopState, call Item, d ToolDescriptor, r ToolResult) error {
	if d.Class != ClassRead {
		ctx = context.WithoutCancel(ctx)
	}
	return t.storeResult(ctx, st, call, r)
}

func (t *Turn) storeResult(ctx context.Context, st *loopState, call Item, r ToolResult) error {
	delete(t.matterNoticeArgs, call.ID)
	it := Item{ID: newID("res_"), Kind: KindToolResult, Trust: TrustUntrustedData, CallID: call.CallID, Tool: call.Tool}
	switch {
	case r.ErrorClass != "":
		it.IsError = true
		template := "status"
		values := map[string]any{"status": r.ErrorClass}
		switch {
		case r.PolicyBlocked:
			template = "blocked-policy"
		case r.ErrorClass == string(toolbroker.ErrPermissionMissing):
			template = "permission-missing"
		case r.ErrorClass == string(toolbroker.ErrReviewOutsideMatter):
			template = "status-message"
			values["message"] = toolbroker.MatterReviewElsewhereMessage
		case r.ErrorClass == string(toolbroker.ErrInvalidArgument) && r.ErrorMessage != "" &&
			(call.Tool == "mux.schedule_followup" || call.Tool == "mux.edit_followup" || call.Tool == "mux.cancel_followup"):
			template = "status-message"
			values["message"] = hostErrorText(r.ErrorMessage)
		}
		it.Result = prompts.MustJSON("tool-runtime/responses/"+template+".mustache", values)
	case r.Restricted:
		st.restricted[call.CallID] = r.Data
		it.Result = r.Receipt
		if len(it.Result) == 0 {
			it.Result = prompts.MustJSON("tool-runtime/responses/restricted-omitted.mustache", nil)
		}
	default:
		it.Result = r.Data
		it.CalendarEvent = r.CalendarEvent
		it.ReceiptSources = r.ReceiptSources
	}
	if err := t.Session.Append(ctx, it); err != nil {
		return err
	}
	if t.Hooks.OnToolResult != nil {
		t.Hooks.OnToolResult(it)
	}
	return nil
}

// resolveApproval checks the decision against the stored approval and the live principal, then
// invokes the call once or writes a declined result. The host deletes the approval after this
// returns, whatever the outcome, so it is single-use.
func (t *Turn) resolveApproval(ctx context.Context, st *loopState, rs *resumeState, byName map[string]ToolDescriptor,
	owners map[string]Registry) error {
	a := rs.approval
	items, err := t.Session.Items(ctx)
	if err != nil {
		return err
	}
	var call *Item
	for _, c := range openCalls(items) {
		if c.CallID == a.CallID {
			c := c
			call = &c
		}
	}
	if call == nil {
		return nil // already resolved
	}
	if call.Tool == NotifyMatterTool {
		call.Args = t.matterNoticeArgs[call.ID]
		defer delete(t.matterNoticeArgs, call.ID)
	}
	pr, _ := owners[call.Tool].(Proposer)
	reject := func(template string) error {
		if pr != nil && a.Proposal != nil && !a.Device {
			_ = pr.Decline(a.Proposal.ID)
		}
		return t.Session.Append(ctx, syntheticResult(*call, "review/"+template, nil))
	}
	switch {
	case rs.decision != Approve:
		return reject("declined")
	case t.now().After(a.ExpiresAt):
		return reject("expired")
	case a.TurnID != t.Principal.TurnID || a.Account != t.Principal.Account || a.Profile != t.Principal.Profile:
		return reject("turn-changed")
	case a.Epoch != t.Principal.Epoch:
		return reject("access-changed")
	case a.Tool != call.Tool || a.ArgsHash != ArgsHash(call.Args):
		return reject("action-changed")
	}
	d, ok := byName[call.Tool]
	reg := owners[call.Tool]
	if !ok || reg == nil || t.Principal.Background || !t.Principal.Intent.Allows(d.Action) ||
		a.Device != d.Device {
		return reject("not-permitted")
	}
	ref := ApprovalRef{ID: a.ID, ArgsHash: a.ArgsHash}
	switch {
	case a.Device && a.ExternalRef != "":
		ref.ID = a.ExternalRef
	case a.Device:
		return reject("device-approval-missing")
	case pr != nil:
		if a.Proposal == nil {
			return reject("missing")
		}
		brokerRef, err := pr.Approve(a.Proposal.ID)
		if err != nil {
			return t.Session.Append(ctx, syntheticResult(*call, "review/invalid", nil))
		}
		ref.ID = brokerRef
	}
	t.status(StateTool, call.Tool, call.Args)
	r, err := reg.Invoke(ctx, t.Principal, call.Tool, call.Args, &ref)
	if err != nil {
		r = ToolResult{ErrorClass: "unknown_outcome"}
	}
	return t.storeInvocationResult(ctx, st, *call, d, r)
}

// errorClassOf returns a typed broker error class, or "internal".
func errorClassOf(err error) string {
	var te *toolbroker.Error
	if errors.As(err, &te) {
		return string(te.Class)
	}
	return "internal"
}

func (t *Turn) readOnlySubmission(it Item) bool {
	return t.Principal.ReadOnly && t.ReadOnlyInputID != "" && it.ID == t.ReadOnlyInputID &&
		it.Kind == KindUser && it.Trust == TrustQuotedData
}

// CloseOpenCalls answers every call that has no result with a synthetic one, for a host that
// restarted while a turn was running or waiting on an approval. Nothing runs later.
func CloseOpenCalls(ctx context.Context, s Session, class, msg string) error {
	items, err := s.Items(ctx)
	if err != nil {
		return err
	}
	for _, c := range openCalls(items) {
		if err := s.Append(ctx, syntheticResult(c, "status-message", map[string]any{"status": class, "message": msg})); err != nil {
			return err
		}
	}
	return nil
}

// unrequestedActionNotice uses only known action scopes and never includes model-supplied arguments.
func unrequestedActionNotice(d ToolDescriptor, intent IntentScope) string {
	var values map[string]any
	switch d.Action {
	case string(toolbroker.ScopeCalendarCreate):
		if intent.Allows(string(ScopeCalendarCreateLocal)) {
			values = map[string]any{"event_for_new_calendar": true}
		} else {
			values = map[string]any{"event": true}
		}
	case string(ScopeCalendarCreateLocal):
		values = map[string]any{"calendar": true}
	default:
		values = map[string]any{"action": actionPhrase(d)}
	}
	return prompts.MustRender("tool-runtime/responses/unrequested-action-notice.mustache", values)
}

// actionPhrase names an action without using the call's arguments.
func actionPhrase(d ToolDescriptor) string {
	var name string
	switch {
	case d.Device:
		name = "device"
	case strings.HasPrefix(d.Action, "email"):
		name = "email"
	case strings.HasPrefix(d.Action, "chat"):
		name = "chat"
	case strings.HasPrefix(d.Action, "drafts"):
		name = "draft"
	case strings.HasPrefix(d.Action, "calendar"):
		name = "calendar"
	case strings.HasPrefix(d.Action, "rule"):
		name = "rule"
	case strings.HasPrefix(d.Action, "feedback"):
		name = "feedback"
	case strings.HasPrefix(d.Action, "blasts"):
		name = "blast"
	default:
		name = "other"
	}
	return prompts.MustRender("tool-runtime/responses/action-phrase.mustache", map[string]any{name: true, "tool": d.Name})
}

func reviewCreationFailure(call Item, class string, values map[string]any) Item {
	message := prompts.MustRender("tool-runtime/responses/review-creation-failed.mustache", values)
	return syntheticResult(call, "status-message", map[string]any{"status": class, "message": message})
}

// hostErrorMax caps a host error message passed to the model.
const hostErrorMax = 300

// hostErrorText is a host error message as the model may see it: control characters and line breaks
// become spaces, runs of spaces collapse, and the text is cut to hostErrorMax runes.
func hostErrorText(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == 0x2028 || r == 0x2029 || unicode.IsSpace(r) {
			if !space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = true
			continue
		}
		if unicode.Is(unicode.Cc, r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		space = false
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if r := []rune(out); len(r) > hostErrorMax {
		out = string(r[:hostErrorMax-1]) + "…"
	}
	return out
}
