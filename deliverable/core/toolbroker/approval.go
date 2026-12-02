package toolbroker

import (
	"context"
	"encoding/json"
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

	key        string
	epoch      uint64
	argsDigest string
	digest     string
}

// ProposalRef is what the caller learns about a proposal.
type ProposalRef struct {
	ID      string    `json:"operation_id"`
	Group   Group     `json:"group"`
	State   OpState   `json:"state"`
	Summary string    `json:"summary"`
	Expires time.Time `json:"expires"`
}

func (p *Proposal) ref() *ProposalRef {
	return &ProposalRef{ID: p.ID, Group: p.Group, State: p.State, Summary: p.Review.Summary, Expires: p.Expires}
}

func (p *Proposal) snapshot() *Proposal {
	cp := *p
	cp.Args = slices.Clone(p.Args)
	return &cp
}

func isReadScope(s Scope) bool {
	return s == ScopeDiscovery || slices.Contains(ReadScopes, s)
}

func (b *Broker) propose(ctx context.Context, t *Tool, c *Call, ss *session) (*Result, string) {
	fail := func(e *Error) (*Result, string) { return &Result{Tool: t.Name, Error: e}, "" }
	argsDigest := canonicalDigest(c.Args)

	if e := b.checkIntent(t, c, ss); e != nil {
		return fail(e)
	}
	b.mu.Lock()
	if c.RequestID != "" {
		if id, ok := ss.requests[c.RequestID]; ok {
			if p := b.proposals[id]; p != nil {
				if p.argsDigest != argsDigest || p.Tool != t.Name {
					b.mu.Unlock()
					return fail(Errorf(ErrInvalidArgument, "request_id was already used for a different request"))
				}
				r := &Result{Tool: t.Name, Proposal: p.ref()}
				b.mu.Unlock()
				return r, p.ID
			}
		}
	}
	pending := 0
	now := b.opts.Now()
	for _, p := range b.proposals {
		b.expireLocked(p, now)
		if p.key == c.key && (p.State == OpPending || p.State == OpApproved) {
			pending++
		}
	}
	if pending >= ss.limits.MaxPending {
		b.mu.Unlock()
		return fail(Errorf(ErrRateLimited, "too many proposals awaiting review"))
	}
	b.mu.Unlock()

	rv, err := safePrepare(ctx, t, c)
	if err != nil {
		return fail(AsError(err))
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
		argsDigest: argsDigest, digest: reviewDigest(c.Args, rv)}

	b.mu.Lock()
	if cur := b.sessions[c.key]; cur == nil || cur.epoch != c.epoch {
		b.mu.Unlock()
		return fail(Errorf(ErrUnauthorized, "access was revoked or changed; reconnect"))
	}
	b.proposals[p.ID] = p
	if c.RequestID != "" {
		ss.requests[c.RequestID] = p.ID
	}
	snap := p.snapshot()
	b.mu.Unlock()

	b.audit(AuditEntry{Event: AuditProposal, Source: ss.src, SessionID: ss.id, Tool: t.Name,
		Outcome: "ok", ProfileID: c.Profile, Operation: p.ID})
	b.notifyProposals([]*Proposal{snap})
	r := &Result{Tool: t.Name, Proposal: snap.ref()}
	_ = r.SetData(map[string]any{"status": "awaiting_review", "operation_id": p.ID,
		"note": "The user must review and approve this in Mux. Nothing was sent or changed yet."})
	return r, p.ID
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
	if ss.src != SourceMuxAI {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, sc := range needed {
		if !isReadScope(sc) && !slices.Contains(ss.intent, sc) {
			return Errorf(ErrApprovalRequired, "this turn has no user request for that action; ask the user in the mux chat")
		}
	}
	return nil
}

func reviewDigest(args json.RawMessage, rv *Review) string {
	return canonicalDigest(args, []byte(rv.Summary), rv.Detail, []byte(rv.ResultClass))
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
		for r, id := range b.refs {
			if id == p.ID {
				delete(b.refs, r)
			}
		}
		return true
	}
	return false
}

// expireSessionLocked cancels every open proposal of a session.
func (b *Broker) expireSessionLocked(key string, state OpState) []*Proposal {
	var out []*Proposal
	now := b.opts.Now()
	for _, p := range b.proposals {
		if p.key == key && (p.State == OpPending || p.State == OpApproved) {
			p.State, p.Updated = state, now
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
		b.notifyProposals([]*Proposal{snap})
		return "", Errorf(ErrStaleReview, "review expired")
	}
	if p.State != OpPending {
		b.mu.Unlock()
		return "", Errorf(ErrStaleReview, "proposal is %s", p.State)
	}
	if ss := b.sessions[p.key]; ss == nil || ss.epoch != p.epoch {
		p.State, p.Updated = OpCancelled, now
		snap := p.snapshot()
		b.mu.Unlock()
		b.notifyProposals([]*Proposal{snap})
		return "", Errorf(ErrStaleReview, "access changed since the proposal")
	}
	ref := "ar_" + randomID(24)
	b.refs[ref] = p.ID
	p.State, p.Updated = OpApproved, now
	snap := p.snapshot()
	b.mu.Unlock()
	b.audit(AuditEntry{Event: AuditApproved, Source: p.Source, SessionID: p.SessionID, Tool: p.Tool,
		Outcome: "ok", ProfileID: p.Profile, Operation: p.ID})
	b.notifyProposals([]*Proposal{snap})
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
		b.notifyProposals([]*Proposal{snap})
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
	rv, err := safePrepare(ctx, t, c)
	if err != nil {
		return finish(OpFailed, &Result{Tool: t.Name, Error: AsError(err)})
	}
	if reviewDigest(c.Args, rv) != p.digest {
		return finish(OpStale, &Result{Tool: t.Name, Error: Errorf(ErrStaleReview, "the action changed since review; propose it again")})
	}
	r, err := safeExecute(ctx, t, c, rv)
	if err != nil {
		return finish(OpFailed, &Result{Tool: t.Name, Error: AsError(err)})
	}
	r.Tool = t.Name
	return finish(OpExecuted, r)
}

func safeExecute(ctx context.Context, t *Tool, c *Call, rv *Review) (r *Result, err error) {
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
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, err := b.lookupLocked(p); err != nil {
		return nil, err
	}
	op := b.proposals[id]
	if op == nil || op.key != p.key {
		return nil, Errorf(ErrNotFound, "no such operation")
	}
	b.expireLocked(op, b.opts.Now())
	return op.snapshot(), nil
}

// OperationFor is Operation for a tool handler's call.
func (c *Call) Operation(id string) (*Proposal, error) {
	return c.b.Operation(Principal{key: c.key, epoch: c.epoch}, id)
}

// Proposals returns a session's proposals, newest last. Host-only (approval cards).
func (b *Broker) Proposals(sessionKey string) []*Proposal {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.opts.Now()
	var out []*Proposal
	for _, p := range b.proposals {
		b.expireLocked(p, now)
		if p.key == sessionKey {
			out = append(out, p.snapshot())
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out
}

// Proposal returns one proposal by ID. Host-only.
func (b *Broker) Proposal(id string) (*Proposal, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.proposals[id]
	if p == nil {
		return nil, false
	}
	b.expireLocked(p, b.opts.Now())
	return p.snapshot(), true
}

// Sweep expires outdated proposals and forgets settled ones older than keep. Hosts call it
// periodically; it returns the proposals that changed state.
func (b *Broker) Sweep(keep time.Duration) []*Proposal {
	b.mu.Lock()
	now := b.opts.Now()
	var changed []*Proposal
	for id, p := range b.proposals {
		if b.expireLocked(p, now) {
			changed = append(changed, p.snapshot())
		}
		if p.State != OpPending && p.State != OpApproved && p.State != OpExecuting && now.Sub(p.Updated) > keep {
			delete(b.proposals, id)
			if ss := b.sessions[p.key]; ss != nil && p.RequestID != "" {
				delete(ss.requests, p.RequestID)
			}
		}
	}
	b.mu.Unlock()
	b.notifyProposals(changed)
	for _, p := range changed {
		b.audit(AuditEntry{Event: AuditExpired, Source: p.Source, SessionID: p.SessionID, Tool: p.Tool,
			Outcome: "ok", ProfileID: p.Profile, Operation: p.ID})
	}
	return changed
}
