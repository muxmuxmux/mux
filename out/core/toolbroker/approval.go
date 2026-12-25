package toolbroker

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"time"
)

// OpState is the lifecycle of a proposal (an operation).
type OpState string

const (
	OpPending   OpState = "pending"   // awaiting human review
	OpApproved  OpState = "approved"  // a single-use ref was minted, not yet executed
	OpDeclined  OpState = "declined"  // the user declined
	OpExpired   OpState = "expired"   // review or approval expired unused
	OpCancelled OpState = "cancelled" // grant change, revocation or session end
	OpStale     OpState = "stale"     // revalidation changed the exact action
	OpExecuting OpState = "executing"
	OpExecuted  OpState = "executed" // the effect was dispatched; see Outcome for provider status
	OpFailed    OpState = "failed"
)

// Proposal is one reviewable action. The host renders Review and the arguments inertly.
type Proposal struct {
	ID        string          `json:"id"` // opaque operation ID
	Source    Source          `json:"source"`
	SessionID string          `json:"session_id"`
	Tool      string          `json:"tool"`
	Group     Group           `json:"group"`
	Profile   string          `json:"profile_id,omitempty"`
	Args      json.RawMessage `json:"args"`
	Review    Review          `json:"review"`
	State     OpState         `json:"state"`
	Created   time.Time       `json:"created"`
	Expires   time.Time       `json:"expires"`
	Updated   time.Time       `json:"updated"`
	Outcome   *Result         `json:"outcome,omitempty"`
	RequestID string          `json:"request_id,omitempty"`
	// AlwaysCard is a tool whose card always shows and offers no Always allow (mux-ai.md "Approval
	// settings").
	AlwaysCard bool `json:"always_card,omitempty"`
	// Reason says why the card shows although the group is allowed: the safety gate's reason or
	// an AlwaysCard tool's CardReason. Such a card offers no Always allow.
	Reason string `json:"reason,omitempty"`

	key         string
	epoch       uint64
	argsDigest  string
	digest      string
	automatic   bool
	policyBlock uint64
}

// ProposalRef is what the caller learns about a proposal.
type ProposalRef struct {
	ID      string    `json:"operation_id"`
	Group   Group     `json:"group"`
	State   OpState   `json:"state"`
	Summary string    `json:"summary"`
	Expires time.Time `json:"expires"`
	// AlwaysCard: the card offers no Always allow.
	AlwaysCard bool `json:"always_card,omitempty"`
	// Reason says why the card shows although its group is allowed.
	Reason string `json:"reason,omitempty"`
}

func (p *Proposal) ref() *ProposalRef {
	return &ProposalRef{ID: p.ID, Group: p.cardGroup(), State: p.State, Summary: p.Review.Summary, Expires: p.Expires,
		AlwaysCard: p.AlwaysCard, Reason: p.Reason}
}

// cardGroup is the group a card may offer "Always allow" for: none for an AlwaysCard tool, so one
// tap can never set a whole group to Allow (mux-ai.md "Approval settings").
// CardGroup is the group a card may offer "Always allow" for, empty when it may offer none.
func (p *Proposal) CardGroup() Group { return p.cardGroup() }

func (p *Proposal) cardGroup() Group {
	if p.AlwaysCard || p.Reason != "" {
		return ""
	}
	return p.Group
}

func (p *Proposal) snapshot() *Proposal {
	cp := *p
	cp.Args = slices.Clone(p.Args)
	return &cp
}

func isReadScope(s Scope) bool {
	return s == ScopeDiscovery || slices.Contains(ReadScopes, s)
}

type requestBinding struct{ tool, argsDigest string }

// claimRequest serializes preparation for one request ID in a broker session.
// The retained operation takes over once that request has a pending review or dispatch.
func (b *Broker) claimRequest(c *Call, ss *session, wait bool) (*Result, string, func()) {
	binding := requestBinding{tool: c.Tool, argsDigest: canonicalDigest(c.Args)}
	mismatch := func() *Result {
		return &Result{Tool: c.Tool, Error: Errorf(ErrInvalidArgument, "request_id was already used for a different request")}
	}
	busy := func() *Result {
		return &Result{Tool: c.Tool, Error: Errorf(ErrBusy, "this request is already in progress")}
	}
	b.expireDue()
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, e := b.lookupLocked(Principal{key: c.key, epoch: c.epoch}); e != nil {
		return &Result{Tool: c.Tool, Error: e}, "", nil
	}
	if p := b.proposals[ss.requests[c.RequestID]]; p != nil {
		if p.epoch != c.epoch {
			return &Result{Tool: c.Tool, Error: Errorf(ErrUnauthorized, "access changed since this request")}, "", nil
		}
		if p.argsDigest != binding.argsDigest || p.Tool != binding.tool {
			return mismatch(), "", nil
		}
		if !p.automatic && !wait {
			return &Result{Tool: c.Tool, Proposal: p.ref()}, p.ID, nil
		}
		switch p.State {
		case OpPending:
			if b.waiters[p.ID] != nil {
				return &Result{Tool: c.Tool, Error: Errorf(ErrApprovalRequired, "this request is already waiting for the user's decision")}, p.ID, nil
			}
			c.waiter = make(chan decision, 1)
			b.waiters[p.ID] = c.waiter
			return &Result{Tool: c.Tool, Proposal: p.ref()}, p.ID, nil
		case OpExecuted, OpFailed, OpStale:
			if p.Outcome == nil {
				return &Result{Tool: c.Tool}, p.ID, nil
			}
			out := *p.Outcome
			out.Tool = c.Tool
			return &out, p.ID, nil
		case OpExecuting:
			return busy(), p.ID, nil
		default:
			return &Result{Tool: c.Tool, Error: Errorf(ErrDenied, "this request already ended (%s); nothing more was done", p.State)}, p.ID, nil
		}
	}
	if current, ok := ss.preparing[c.RequestID]; ok {
		if current != binding {
			return mismatch(), "", nil
		}
		return busy(), "", nil
	}
	if ss.preparing == nil {
		ss.preparing = make(map[string]requestBinding)
	}
	ss.preparing[c.RequestID] = binding
	return nil, "", func() {
		b.mu.Lock()
		delete(ss.preparing, c.RequestID)
		b.mu.Unlock()
	}
}

func (b *Broker) propose(ctx context.Context, t *Tool, c *Call, ss *session, wait bool) (*Result, string) {
	fail := func(e *Error) (*Result, string) { return &Result{Tool: t.Name, Error: e}, "" }
	if ss.matterThread {
		return fail(Errorf(ErrReviewOutsideMatter, MatterReviewElsewhereMessage))
	}
	argsDigest := canonicalDigest(c.Args)

	b.expireDue()
	b.mu.Lock()
	now := b.opts.Now()
	full := b.reviewsFullLocked(c.key, ss)
	b.mu.Unlock()
	if full != nil {
		return fail(full)
	}

	rv, err := b.prepare(ctx, t, c)
	if err != nil {
		return fail(AsError(err))
	}
	if !c.Grant.ConversationsAllowed(rv.Conversations) {
		return fail(errOutsideConversations())
	}
	// Only valid proposals count against the rate, so a client's mistakes do not lock it out.
	if !ss.props.take(now) {
		return fail(Errorf(ErrRateLimited, "proposal rate limit reached; retry later"))
	}
	ttl := b.opts.ApprovalTTL
	if rv.TTL > 0 && rv.TTL < ttl {
		ttl = rv.TTL
	}
	p := &Proposal{ID: "op_" + randomID(12), Source: ss.src, SessionID: ss.id, Tool: t.Name, Group: t.groupFor(c),
		Profile: c.Profile, Args: slices.Clone(c.Args), Review: *rv, State: OpPending, Created: now,
		Updated: now, Expires: now.Add(ttl), RequestID: c.RequestID, key: c.key, epoch: c.epoch,
		argsDigest: argsDigest, digest: reviewDigest(c.Args, rv), AlwaysCard: t.AlwaysCard}
	if c.gate != "" {
		p.Reason = c.gate
	} else if t.AlwaysCard {
		p.Reason = t.CardReason
	}

	b.mu.Lock()
	if _, err := b.lookupLocked(Principal{key: c.key, epoch: c.epoch}); err != nil {
		b.mu.Unlock()
		return fail(err)
	}
	// Another call of this session may have added a review while this one was prepared.
	if full := b.reviewsFullLocked(c.key, ss); full != nil {
		b.mu.Unlock()
		return fail(full)
	}
	b.proposals[p.ID] = p
	if c.RequestID != "" {
		ss.requests[c.RequestID] = p.ID
	}
	if wait {
		// Registered with the proposal, and kept by the call, so a decision that arrives before the
		// call starts to wait is still its to carry out.
		c.waiter = make(chan decision, 1)
		b.waiters[p.ID] = c.waiter
	}
	snap := p.snapshot()
	b.mu.Unlock()

	b.audit(AuditEntry{Event: AuditProposal, Source: ss.src, SessionID: ss.id, Tool: t.Name,
		Outcome: "ok", ProfileID: c.Profile, Operation: p.ID})
	b.notifyProposals([]*Proposal{snap})
	r := &Result{Tool: t.Name, Proposal: snap.ref()}
	_ = r.SetData(map[string]any{"status": "waiting_for_user", "operation_id": p.ID})
	return r, p.ID
}

// reviewsFullLocked refuses another review when the session already has its most open ones.
func (b *Broker) reviewsFullLocked(key string, ss *session) *Error {
	open := 0
	for _, p := range b.proposals {
		if p.key == key && (p.State == OpPending || p.State == OpApproved) {
			open++
		}
	}
	if open >= ss.limits.MaxPending {
		return Errorf(ErrRateLimited, "too many proposals awaiting review")
	}
	return nil
}

// decision is what a waiting call learns: an approval ref, or the state that ended the wait.
type decision struct {
	ref   string
	state OpState
}

// signalLocked tells a waiting call about a proposal's decision. Called with b.mu held.
func (b *Broker) signalLocked(id string, d decision) {
	if ch := b.waiters[id]; ch != nil {
		delete(b.waiters, id)
		select {
		case ch <- d:
		default:
		}
	}
}

// await blocks until the user decides a proposal, it expires, or ctx ends, and then returns the
// action's real outcome (mcp-server.md "Actions and approvals"). An approved action runs here.
func (b *Broker) await(ctx context.Context, t *Tool, c *Call, id string) (*Result, string) {
	b.mu.Lock()
	ch := c.waiter
	p := b.proposals[id]
	b.mu.Unlock()
	if ch == nil || p == nil {
		return &Result{Tool: t.Name, Error: Errorf(ErrCancelled, "the request ended before the user decided; nothing was done")}, id
	}
	wait := b.opts.ApprovalWait
	if left := p.Expires.Sub(b.opts.Now()); left < wait {
		wait = left
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	var d decision
	select {
	case d = <-ch:
	case <-timer.C:
		d = b.endWait(id, ch, OpExpired)
	case <-ctx.Done():
		d = b.endWait(id, ch, OpCancelled)
	}
	switch {
	case d.ref != "":
		// The user approved: run it even if the caller has gone, so the outcome is never unknown
		// to Mux; the caller learns it from the operation status.
		c.deadline = b.callDeadline(c.Source) // the user's time to decide was not Mux's work
		return b.executeRef(context.WithoutCancel(ctx), t, c, d.ref)
	case d.state == OpDeclined:
		return &Result{Tool: t.Name, Error: Errorf(ErrDenied, "the user declined; nothing was done")}, id
	case d.state == OpExpired:
		return &Result{Tool: t.Name, Error: Errorf(ErrTimeout, "the user did not answer in time; nothing was done")}, id
	}
	return &Result{Tool: t.Name, Error: Errorf(ErrCancelled, "the request was cancelled before the user decided; nothing was done")}, id
}

// endWait stops waiting: a decision that arrived meanwhile wins; otherwise the proposal ends in
// state and nothing happens.
func (b *Broker) endWait(id string, ch chan decision, state OpState) decision {
	b.mu.Lock()
	select {
	case d := <-ch:
		// A decision was signalled, which removed the waiter and left the decision in ch; take it.
		b.mu.Unlock()
		return d
	default:
	}
	delete(b.waiters, id)
	p := b.proposals[id]
	var snap *Proposal
	if p != nil && p.State == OpPending {
		p.State, p.Updated = state, b.opts.Now()
		snap = p.snapshot()
	}
	b.mu.Unlock()
	switch {
	case snap == nil:
	case state == OpExpired:
		b.reportExpired([]*Proposal{snap})
	default:
		b.notifyProposals([]*Proposal{snap})
	}
	return decision{state: state}
}

// checkIntent checks a change's per-call action grants and, for the mux assistant, that the turn's verified
// intent covers every non-read scope. Allow and Ask both pass through it.
func (b *Broker) checkIntent(t *Tool, c *Call, ss *session) *Error {
	needed := slices.Clone(t.Scopes)
	if t.ActionScopes != nil {
		extra := t.ActionScopes(c)
		for _, sc := range extra {
			if !c.Grant.HasScope(sc) {
				return Errorf(ErrNotFound, "no such tool action")
			}
		}
		needed = append(needed, extra...)
	}
	c.intentScopes = needed
	b.mu.Lock()
	defer b.mu.Unlock()
	return checkIntentLocked(c, ss)
}

func checkIntentLocked(c *Call, ss *session) *Error {
	if ss.src != SourceMuxAI {
		return nil
	}
	for _, sc := range c.intentScopes {
		if !isReadScope(sc) && !slices.Contains(ss.intent, sc) {
			return &Error{Class: ErrApprovalRequired, Message: "this turn has no user request for that action; ask the user in the mux chat", MissingIntent: sc}
		}
	}
	return nil
}

func reviewDigest(args json.RawMessage, rv *Review) string {
	parts := [][]byte{[]byte(rv.Summary), rv.Detail, []byte(rv.ResultClass)}
	if rv.Binding != "" {
		parts = append(parts, []byte(rv.Binding))
	}
	return canonicalDigest(args, parts...)
}

// callDeadline is when Mux's own work on a call starting now must end, or zero for no limit.
func (b *Broker) callDeadline(src Source) time.Time {
	if src != SourceMCPClient {
		return time.Time{}
	}
	return time.Now().Add(b.opts.CallLimit)
}

// bounded limits ctx to what is left of the call's time.
func (c *Call) bounded(ctx context.Context) (context.Context, context.CancelFunc) {
	if c.deadline.IsZero() {
		return ctx, func() {}
	}
	return context.WithDeadline(ctx, c.deadline)
}

// overtime names the call limit as the reason when it stopped work that the caller still wanted.
func overtime(ctx, work context.Context, err error) error {
	if err == nil || ctx.Err() != nil || !errors.Is(work.Err(), context.DeadlineExceeded) || AsError(err).Class != ErrInternal {
		return err
	}
	return Errorf(ErrTemporarilyUnavailable, "this took too long, so nothing was done; try again later")
}

// prepare runs a tool's Prepare within the call's time. The action itself is never bounded: a
// dispatch that is cut short would have an uncertain outcome.
func (b *Broker) prepare(ctx context.Context, t *Tool, c *Call) (*Review, error) {
	work, cancel := c.bounded(ctx)
	defer cancel()
	rv, err := safePrepare(work, t, c)
	return rv, overtime(ctx, work, err)
}

func safePrepare(ctx context.Context, t *Tool, c *Call) (rv *Review, err error) {
	defer func() {
		if p := recover(); p != nil {
			rv, err = nil, Errorf(ErrInternal, "internal error")
		}
	}()
	if t.Prepare == nil {
		// A read the user set to Ask: the card names the tool.
		title := t.Title
		if title == "" {
			title = t.Name
		}
		return &Review{Summary: title}, nil
	}
	rv, err = t.Prepare(ctx, c)
	if err == nil && rv == nil {
		err = Errorf(ErrInternal, "no review")
	}
	return rv, err
}

// expireLocked moves an outdated pending or approved proposal to expired.
func (b *Broker) expireLocked(p *Proposal, now time.Time) bool {
	if (p.State == OpPending || p.State == OpApproved) && !now.Before(p.Expires) {
		p.State, p.Updated = OpExpired, now
		b.signalLocked(p.ID, decision{state: OpExpired})
		for r, id := range b.refs {
			if id == p.ID {
				delete(b.refs, r)
			}
		}
		return true
	}
	return false
}

// expireDue expires every outdated proposal and reports each one once. Whatever reads proposals
// calls it first, so expiry needs no timer.
func (b *Broker) expireDue() {
	b.mu.Lock()
	now := b.opts.Now()
	var expired []*Proposal
	for _, p := range b.proposals {
		if b.expireLocked(p, now) {
			expired = append(expired, p.snapshot())
		}
	}
	b.mu.Unlock()
	b.reportExpired(expired)
}

// reportExpired records and announces proposals that ran out unused.
func (b *Broker) reportExpired(ps []*Proposal) {
	for _, p := range ps {
		b.audit(AuditEntry{Event: AuditExpired, Source: p.Source, SessionID: p.SessionID, Tool: p.Tool,
			Outcome: "ok", ProfileID: p.Profile, Operation: p.ID})
	}
	b.notifyProposals(ps)
}

// expireSessionLocked cancels every open proposal of a session.
func (b *Broker) expireSessionLocked(key string, state OpState) []*Proposal {
	var out []*Proposal
	now := b.opts.Now()
	for _, p := range b.proposals {
		if p.key == key && (p.State == OpPending || p.State == OpApproved) {
			p.State, p.Updated = state, now
			b.signalLocked(p.ID, decision{state: state})
			out = append(out, p.snapshot())
		}
	}
	for r, id := range b.refs {
		if p := b.proposals[id]; p != nil && p.key == key {
			delete(b.refs, r)
		}
	}
	return out
}

func (b *Broker) notifyProposals(ps []*Proposal) {
	for _, p := range ps {
		b.observe(Activity{Time: b.opts.Now(), Phase: PhaseProposal, Source: p.Source,
			SessionID: p.SessionID, Tool: p.Tool, Proposal: p})
	}
}

// Approve is the trusted host's fresh human approval of one pending proposal. It returns a
// single-use approval ref bound to the proposal's principal, epoch, tool and exact arguments.
// Only host UI code may call it; no tool, model or client path reaches it.
func (b *Broker) Approve(proposalID string) (string, error) {
	b.mu.Lock()
	p := b.proposals[proposalID]
	now := b.opts.Now()
	if p == nil {
		b.mu.Unlock()
		return "", Errorf(ErrNotFound, "no such proposal")
	}
	if b.expireLocked(p, now) {
		snap := p.snapshot()
		b.mu.Unlock()
		b.reportExpired([]*Proposal{snap})
		return "", Errorf(ErrStaleReview, "review expired")
	}
	if p.State != OpPending {
		b.mu.Unlock()
		return "", Errorf(ErrStaleReview, "proposal is %s", p.State)
	}
	ss, accessErr := b.lookupLocked(Principal{key: p.key, epoch: p.epoch})
	if accessErr != nil || ss.policy.Decide(p.Group) == DecisionNever {
		p.State, p.Updated = OpCancelled, now
		b.signalLocked(p.ID, decision{state: OpCancelled})
		snap := p.snapshot()
		b.mu.Unlock()
		b.notifyProposals([]*Proposal{snap})
		return "", Errorf(ErrStaleReview, "access changed since the proposal")
	}
	ref := "ar_" + randomID(24)
	b.refs[ref] = p.ID
	p.State, p.Updated = OpApproved, now
	p.policyBlock = ss.policyBlocks[p.Group]
	waiting := b.waiters[p.ID] != nil
	b.signalLocked(p.ID, decision{ref: ref})
	snap := p.snapshot()
	b.mu.Unlock()
	b.audit(AuditEntry{Event: AuditApproved, Source: p.Source, SessionID: p.SessionID, Tool: p.Tool,
		Outcome: "ok", ProfileID: p.Profile, Operation: p.ID})
	b.notifyProposals([]*Proposal{snap})
	if waiting {
		// The call that asked is waiting and carries the action out itself.
		return "", nil
	}
	return ref, nil
}

// Decline is the trusted host's decline of a pending proposal.
func (b *Broker) Decline(proposalID string) error {
	b.mu.Lock()
	p := b.proposals[proposalID]
	if p == nil || (p.State != OpPending && p.State != OpApproved) {
		b.mu.Unlock()
		return Errorf(ErrNotFound, "no open proposal")
	}
	p.State, p.Updated = OpDeclined, b.opts.Now()
	b.signalLocked(p.ID, decision{state: OpDeclined})
	for r, id := range b.refs {
		if id == p.ID {
			delete(b.refs, r)
		}
	}
	snap := p.snapshot()
	b.mu.Unlock()
	b.audit(AuditEntry{Event: AuditDeclined, Source: p.Source, SessionID: p.SessionID, Tool: p.Tool,
		Outcome: "ok", ProfileID: p.Profile, Operation: p.ID})
	b.notifyProposals([]*Proposal{snap})
	return nil
}

// ExecuteApproved runs an approved proposal on behalf of its session. The MCP host calls it right
// after Approve when the user taps Send in the client chat; the mux assistant instead passes the ref to Invoke
// on its next loop step.
func (b *Broker) ExecuteApproved(ctx context.Context, ref string) *Result {
	b.mu.Lock()
	p := b.proposals[b.refs[ref]]
	var pr Principal
	var tool string
	var args json.RawMessage
	if p != nil {
		pr, tool, args = Principal{key: p.key, epoch: p.epoch}, p.Tool, slices.Clone(p.Args)
	}
	b.mu.Unlock()
	if p == nil {
		return &Result{Error: Errorf(ErrStaleReview, "approval is no longer valid")}
	}
	return b.Invoke(ctx, pr, tool, args, ref)
}

// executeRef consumes ref for exactly this call, revalidates the review and executes.
func (b *Broker) executeRef(ctx context.Context, t *Tool, c *Call, ref string) (*Result, string) {
	fail := func(e *Error, op string) (*Result, string) { return &Result{Tool: t.Name, Error: e}, op }
	now := b.opts.Now()
	b.mu.Lock()
	id, ok := b.refs[ref]
	delete(b.refs, ref) // single use, even when the checks below fail
	p := b.proposals[id]
	if !ok || p == nil {
		b.mu.Unlock()
		return fail(Errorf(ErrApprovalRequired, "approval is missing or already used"), "")
	}
	if b.expireLocked(p, now) {
		snap := p.snapshot()
		b.mu.Unlock()
		b.reportExpired([]*Proposal{snap})
		return fail(Errorf(ErrStaleReview, "approval expired"), p.ID)
	}
	if p.State != OpApproved || p.key != c.key || p.epoch != c.epoch || p.Tool != t.Name ||
		p.argsDigest != canonicalDigest(c.Args) {
		b.mu.Unlock()
		return fail(Errorf(ErrApprovalRequired, "approval does not match this call"), p.ID)
	}
	p.State, p.Updated = OpExecuting, now
	b.mu.Unlock()

	c.Approved, c.OperationID = true, p.ID
	finish := func(state OpState, r *Result) (*Result, string) {
		b.mu.Lock()
		p.State, p.Updated, p.Outcome = state, b.opts.Now(), r.redacted()
		snap := p.snapshot()
		b.mu.Unlock()
		outcome := "ok"
		if r.Error != nil {
			outcome = string(r.Error.Class)
		}
		b.audit(AuditEntry{Event: AuditExecuted, Source: p.Source, SessionID: p.SessionID, Tool: p.Tool,
			Outcome: outcome, ProfileID: p.Profile, Operation: p.ID})
		b.notifyProposals([]*Proposal{snap})
		return r, p.ID
	}
	rv, err := b.prepare(ctx, t, c)
	if err != nil {
		return finish(OpFailed, &Result{Tool: t.Name, Error: AsError(err)})
	}
	if !c.Grant.ConversationsAllowed(rv.Conversations) {
		return finish(OpFailed, &Result{Tool: t.Name, Error: errOutsideConversations()})
	}
	if reviewDigest(c.Args, rv) != p.digest {
		return finish(OpStale, &Result{Tool: t.Name, Error: Errorf(ErrStaleReview, "the action changed since review; propose it again")})
	}
	if e := b.checkDispatchProfile(ctx, c); e != nil {
		return finish(OpCancelled, &Result{Tool: t.Name, Error: e})
	}
	b.mu.Lock()
	live, e := b.lookupLocked(Principal{key: c.key, epoch: c.epoch})
	if e == nil && (live.policy.Decide(p.Group) == DecisionNever || live.policyBlocks[p.Group] != p.policyBlock) {
		e = Errorf(ErrDenied, "approval settings changed before dispatch; nothing was done")
	}
	if e == nil && ctx.Err() != nil {
		e = cancelledDispatch()
	}
	b.mu.Unlock()
	if e != nil {
		return finish(OpCancelled, &Result{Tool: t.Name, Error: e})
	}
	r, err := safeExecute(ctx, t, c, rv)
	if err != nil {
		return finish(OpFailed, &Result{Tool: t.Name, Error: AsError(err)})
	}
	r.Tool = t.Name
	return finish(OpExecuted, r)
}

func cancelledDispatch() *Error {
	return Errorf(ErrCancelled, "the request was cancelled before dispatch; nothing was done")
}

func (b *Broker) checkDispatchProfile(ctx context.Context, c *Call) *Error {
	if ctx.Err() != nil {
		return cancelledDispatch()
	}
	if c.Profile != "" && b.opts.ProfileGate != nil {
		return AsError(b.opts.ProfileGate(c.Profile))
	}
	return nil
}

func safeExecute(ctx context.Context, t *Tool, c *Call, rv *Review) (r *Result, err error) {
	// A client that disconnects does not stop an action that has started: cutting it short could
	// leave its result unknown (mcp-server.md "Actions and approvals"). The mux assistant's Stop does.
	if c.Source == SourceMCPClient {
		ctx = context.WithoutCancel(ctx)
	}
	defer func() {
		if p := recover(); p != nil {
			r, err = nil, Errorf(ErrInternal, "internal error")
		}
	}()
	if t.Execute == nil {
		r, err = t.Run(ctx, c)
	} else {
		r, err = t.Execute(ctx, c, rv)
	}
	if err == nil && r == nil {
		r = &Result{}
	}
	return r, err
}

// Operation returns a proposal owned by p's session, for get_operation. Others are not_found.
func (b *Broker) Operation(p Principal, id string) (*Proposal, error) {
	b.expireDue()
	b.mu.Lock()
	defer b.mu.Unlock()
	ss, err := b.lookupLocked(p)
	if err != nil {
		return nil, err
	}
	op := b.proposals[id]
	if op == nil || op.key != p.key || (op.automatic && op.epoch != ss.epoch) {
		return nil, Errorf(ErrNotFound, "no such operation")
	}
	return op.snapshot(), nil
}

// OperationFor is Operation for a tool handler's call.
func (c *Call) Operation(id string) (*Proposal, error) {
	return c.b.Operation(Principal{key: c.key, epoch: c.epoch}, id)
}

// Proposals returns a session's proposals, newest last. Host-only (approval cards).
func (b *Broker) Proposals(sessionKey string) []*Proposal {
	b.expireDue()
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []*Proposal
	for _, p := range b.proposals {
		if p.key == sessionKey {
			out = append(out, p.snapshot())
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out
}

// Proposal returns one proposal by ID. Host-only.
func (b *Broker) Proposal(id string) (*Proposal, bool) {
	b.expireDue()
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.proposals[id]
	if p == nil {
		return nil, false
	}
	return p.snapshot(), true
}

// forgetClosedLocked drops the settled operations of sessions that ended at least an ApprovalTTL
// ago. A live session keeps every operation: a repeated request_id must find the original, however
// old, and never run again. A closed session's key cannot return, so nothing can ask for its
// operations.
func (b *Broker) forgetClosedLocked(now time.Time) {
	for id, p := range b.proposals {
		if b.sessions[p.key] == nil && p.State != OpExecuting && now.Sub(p.Updated) >= b.opts.ApprovalTTL {
			delete(b.proposals, id)
		}
	}
}

// errOutsideConversations refuses a change outside the grant's conversation binding.
func errOutsideConversations() *Error {
	return Errorf(ErrDenied, "this run may only reach its own chat; nothing was sent or changed")
}
