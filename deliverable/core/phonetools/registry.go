package phonetools

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"
)

// Source is where a principal's calls come from. Only interactive sessions may use phone tools.
type Source string

const (
	// SourceInteractive is a Mux AI session the user is driving in the visible app.
	SourceInteractive Source = "interactive"
	// SourceBackground is a rule turn, Core event or any other unattended caller.
	SourceBackground Source = "background"
)

// Principal identifies the caller. Only the trusted host issues one (OpenSession); wire JSON never
// sets it.
type Principal struct {
	Session string
	Profile string
	Epoch   uint64
	Source  Source
}

// Outcome is the typed end of every call (phone-tools.md "Outcomes").
type Outcome string

const (
	OK                 Outcome = "ok"
	Unavailable        Outcome = "unavailable"
	NotEnabled         Outcome = "not_enabled"
	PermissionMissing  Outcome = "permission_missing"
	ForegroundRequired Outcome = "foreground_required"
	ApprovalRequired   Outcome = "approval_required"
	Denied             Outcome = "denied"
	Cancelled          Outcome = "cancelled"
	Busy               Outcome = "busy"
	Timeout            Outcome = "timeout"
	InvalidArgument    Outcome = "invalid_argument"
)

// hostOutcomes are the outcomes a host may report in a completion.
var hostOutcomes = map[Outcome]bool{
	OK: true, Unavailable: true, PermissionMissing: true, ForegroundRequired: true,
	Denied: true, Cancelled: true, Busy: true, Timeout: true,
}

// Descriptor is one tool as List returns it.
type Descriptor struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
	// Consent is the tool's usual class; phone.flashlight.set needs no approval to turn off.
	Consent     Consent     `json:"consent"`
	ResultClass ResultClass `json:"result_class"`
	// Enabled is false for a session tool the user has not turned on for this session.
	Enabled bool `json:"enabled"`
}

// Result is the answer to one Invoke.
type Result struct {
	Outcome    Outcome        `json:"outcome"`
	Result     map[string]any `json:"result,omitempty"`
	ProposalID string         `json:"proposal_id,omitempty"`
	Message    string         `json:"message,omitempty"`
}

// Decision reports the user's answer to an approval card to the agent engine, which repeats the
// call with Ref when Approved.
type Decision struct {
	ProposalID string
	Session    string
	Approved   bool
	Ref        string
}

// AuditEntry is one audit record: session, tool, time and outcome only.
type AuditEntry struct {
	Time    time.Time `json:"time"`
	Session string    `json:"session"`
	Tool    string    `json:"tool"`
	Outcome Outcome   `json:"outcome"`
}

const (
	// MaxQueued is how many requests may wait behind the active one.
	MaxQueued = 4
	// DefaultApprovalTTL bounds both an open approval card and an unused approval reference.
	DefaultApprovalTTL = 2 * time.Minute
	maxAudit           = 500
)

// Options configures a Registry. Zero values use the defaults.
type Options struct {
	// Emit publishes an event to the native host (core-api.md "Phone tool bridge").
	Emit        func(map[string]any)
	Now         func() time.Time
	ApprovalTTL time.Duration
	// Deadline overrides every request's deadline; tests use it.
	Deadline time.Duration
	// OnDecision tells the agent engine about an approval decision.
	OnDecision func(Decision)
}

type session struct {
	profile string
	epoch   uint64
	enabled map[string]bool
}

type binding struct {
	session string
	epoch   uint64
	tool    string
	digest  string
	class   ResultClass
}

type proposal struct {
	id      string
	b       binding
	timer   *time.Timer
	expires time.Time
}

type approval struct {
	b       binding
	expires time.Time
}

type request struct {
	id       string
	p        Principal
	tool     *Tool
	args     map[string]any
	deadline time.Duration
	timer    *time.Timer
	started  bool
	done     chan Result
}

// Registry is the device's phone.* registry. It runs at most one device request at a time.
type Registry struct {
	mu        sync.Mutex
	opts      Options
	out       []map[string]any
	decisions []Decision
	caps      map[string]bool
	visible   bool
	unlocked  bool
	sessions  map[string]*session
	proposal  *proposal
	refs      map[string]*approval
	active    *request
	queue     []*request
	audit     []AuditEntry
	nextEpoch uint64
}

// New returns an empty registry. No tool is available until the host reports its capabilities.
func New(opts Options) *Registry {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.ApprovalTTL <= 0 {
		opts.ApprovalTTL = DefaultApprovalTTL
	}
	return &Registry{opts: opts, caps: map[string]bool{}, sessions: map[string]*session{}, refs: map[string]*approval{}}
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// unlock releases the lock, then publishes queued events and decisions outside it.
func (r *Registry) unlock() {
	out, decisions := r.out, r.decisions
	r.out, r.decisions = nil, nil
	r.mu.Unlock()
	if r.opts.Emit != nil {
		for _, e := range out {
			r.opts.Emit(e)
		}
	}
	if r.opts.OnDecision != nil {
		for _, d := range decisions {
			r.opts.OnDecision(d)
		}
	}
}

func (r *Registry) foreground() bool { return r.visible && r.unlocked }

// OpenSession starts an interactive agent session for profile and returns its principal.
func (r *Registry) OpenSession(profile string) Principal {
	r.mu.Lock()
	defer r.unlock()
	r.nextEpoch++
	id := newID()
	r.sessions[id] = &session{profile: profile, epoch: r.nextEpoch, enabled: map[string]bool{}}
	return Principal{Session: id, Profile: profile, Epoch: r.nextEpoch, Source: SourceInteractive}
}

// Current returns the session's principal with its current epoch.
func (r *Registry) Current(id string) (Principal, bool) {
	r.mu.Lock()
	defer r.unlock()
	s := r.sessions[id]
	if s == nil {
		return Principal{}, false
	}
	return Principal{Session: id, Profile: s.profile, Epoch: s.epoch, Source: SourceInteractive}, true
}

// EndSession ends a session and cancels everything it has pending.
func (r *Registry) EndSession(id string) {
	r.mu.Lock()
	defer r.unlock()
	if r.sessions[id] == nil {
		return
	}
	delete(r.sessions, id)
	r.revokeLocked(id, "session_ended")
}

// EndAllSessions ends every session, for a profile switch or the feature being turned off.
func (r *Registry) EndAllSessions() {
	r.mu.Lock()
	defer r.unlock()
	for id := range r.sessions {
		delete(r.sessions, id)
		r.revokeLocked(id, "session_ended")
	}
}

// SetEnabled turns a session tool on or off for a session. Turning one off raises the session's
// epoch, which cancels pending work and invalidates unused approvals.
func (r *Registry) SetEnabled(id, tool string, enabled bool) bool {
	r.mu.Lock()
	defer r.unlock()
	s := r.sessions[id]
	t, ok := byName[tool]
	if s == nil || !ok || t.consent != nil && t.Consent(map[string]any{}) != ConsentSession {
		return false
	}
	if s.enabled[tool] == enabled {
		return true
	}
	if enabled {
		s.enabled[tool] = true
		return true
	}
	delete(s.enabled, tool)
	r.nextEpoch++
	s.epoch = r.nextEpoch
	r.revokeLocked(id, "revoked")
	return true
}

// revokeLocked cancels the session's requests, closes its approval card and drops its approvals.
func (r *Registry) revokeLocked(id, reason string) {
	for _, q := range append([]*request{r.active}, r.queue...) {
		if q != nil && q.p.Session == id {
			r.finishLocked(q, Result{Outcome: Cancelled, Message: reason}, reason)
		}
	}
	if r.proposal != nil && r.proposal.b.session == id {
		r.closeProposalLocked(false)
	}
	for ref, a := range r.refs {
		if a.b.session == id {
			delete(r.refs, ref)
		}
	}
}

// SetCapabilities records the tools this host supports. Unknown names are ignored.
func (r *Registry) SetCapabilities(names []string) {
	r.mu.Lock()
	defer r.unlock()
	r.caps = map[string]bool{}
	for _, n := range names {
		if _, ok := byName[n]; ok {
			r.caps[n] = true
		}
	}
}

// SetHostState records whether the app is visible and the device unlocked. Leaving the foreground
// cancels foreground work and closes the approval card.
func (r *Registry) SetHostState(visible, unlocked bool) {
	r.mu.Lock()
	defer r.unlock()
	r.visible, r.unlocked = visible, unlocked
	if r.foreground() {
		return
	}
	for _, q := range append([]*request{r.active}, r.queue...) {
		if q != nil && q.tool.Foreground {
			r.finishLocked(q, Result{Outcome: Cancelled, Message: "mux left the foreground"}, "background")
		}
	}
	if r.proposal != nil {
		r.closeProposalLocked(false)
	}
}

// List returns the tools an interactive session may see on this host. Any other principal gets
// nothing.
func (r *Registry) List(_ context.Context, p Principal) []Descriptor {
	r.mu.Lock()
	defer r.unlock()
	s := r.liveSessionLocked(p)
	if s == nil {
		return nil
	}
	var out []Descriptor
	for _, t := range catalog {
		if !r.caps[t.Name] {
			continue
		}
		c := t.consent(map[string]any{"enabled": true})
		out = append(out, Descriptor{
			Name: t.Name, Description: t.Description, InputSchema: json.RawMessage(t.Schema),
			Consent: c, ResultClass: t.Class, Enabled: c != ConsentSession || s.enabled[t.Name],
		})
	}
	return out
}

func (r *Registry) liveSessionLocked(p Principal) *session {
	if p.Source != SourceInteractive {
		return nil
	}
	s := r.sessions[p.Session]
	if s == nil || s.epoch != p.Epoch || s.profile != p.Profile {
		return nil
	}
	return s
}

func digest(tool string, args map[string]any) string {
	data, _ := json.Marshal(args)
	h := sha256.New()
	h.Write([]byte(tool))
	h.Write([]byte{0})
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// Invoke runs one tool call for p and blocks until it ends or ctx is done. approvalRef is the
// reference from an approved Decision; per-use tools without one return ApprovalRequired.
func (r *Registry) Invoke(ctx context.Context, p Principal, name string, args json.RawMessage, approvalRef string) Result {
	res, q := r.admit(p, name, args, approvalRef)
	if q == nil {
		r.record(p.Session, name, res.Outcome)
		return res
	}
	select {
	case res = <-q.done:
		return res
	case <-ctx.Done():
		r.mu.Lock()
		r.finishLocked(q, Result{Outcome: Cancelled, Message: "the call was cancelled"}, "cancelled")
		r.unlock()
		return <-q.done
	}
}

// admit validates a call and either answers it at once or queues a request.
func (r *Registry) admit(p Principal, name string, raw json.RawMessage, ref string) (Result, *request) {
	r.mu.Lock()
	defer r.unlock()
	t, ok := byName[name]
	if !ok {
		return Result{Outcome: Unavailable, Message: "no such tool"}, nil
	}
	if p.Source != SourceInteractive {
		return Result{Outcome: Unavailable, Message: "phone tools need an interactive session"}, nil
	}
	s := r.sessions[p.Session]
	if s == nil || s.profile != p.Profile {
		return Result{Outcome: Unavailable, Message: "no such session"}, nil
	}
	if s.epoch != p.Epoch {
		return Result{Outcome: Cancelled, Message: "the session's grants changed"}, nil
	}
	if !r.caps[name] {
		return Result{Outcome: Unavailable, Message: "not supported on this device"}, nil
	}
	args, err := t.parse(raw)
	if err != nil {
		return Result{Outcome: InvalidArgument, Message: err.Error()}, nil
	}
	if t.Foreground && !r.foreground() {
		return Result{Outcome: ForegroundRequired, Message: "ask the user to open mux"}, nil
	}
	b := binding{session: p.Session, epoch: p.Epoch, tool: name, digest: digest(name, args), class: t.Class}
	switch t.Consent(args) {
	case ConsentSession:
		if !s.enabled[name] {
			return Result{Outcome: NotEnabled, Message: "the user has not turned this tool on for this session"}, nil
		}
	case ConsentPerUse:
		if ref == "" {
			return r.proposeLocked(b, t, args), nil
		}
		a := r.refs[ref]
		if a == nil || a.b != b || !r.opts.Now().Before(a.expires) {
			return Result{Outcome: Denied, Message: "the approval does not match this call"}, nil
		}
		delete(r.refs, ref)
	}
	q := &request{id: newID(), p: p, tool: t, args: args, done: make(chan Result, 1)}
	q.deadline = time.Duration(t.deadline(args)) * time.Millisecond
	if r.opts.Deadline > 0 {
		q.deadline = r.opts.Deadline
	}
	if r.active == nil {
		r.startLocked(q)
		return Result{}, q
	}
	if len(r.queue) >= MaxQueued {
		return Result{Outcome: Busy, Message: "another device request is running"}, nil
	}
	r.queue = append(r.queue, q)
	return Result{}, q
}

// proposeLocked opens the device's one approval card for b.
func (r *Registry) proposeLocked(b binding, t *Tool, args map[string]any) Result {
	if r.proposal != nil {
		return Result{Outcome: Busy, Message: "another approval is waiting for the user"}
	}
	now := r.opts.Now()
	pr := &proposal{id: newID(), b: b, expires: now.Add(r.opts.ApprovalTTL)}
	id := pr.id
	pr.timer = time.AfterFunc(r.opts.ApprovalTTL, func() {
		r.mu.Lock()
		defer r.unlock()
		if r.proposal != nil && r.proposal.id == id {
			r.closeProposalLocked(false)
		}
	})
	r.proposal = pr
	r.out = append(r.out, map[string]any{
		"type": "phone.approval", "proposal_id": id, "session_id": b.session, "tool": t.Name,
		"description": t.Description, "args": args, "result_class": t.Class,
		"expires_at": pr.expires.UnixMilli(),
	})
	return Result{Outcome: ApprovalRequired, ProposalID: id, Message: "the user must approve this in mux"}
}

func (r *Registry) closeProposalLocked(approved bool) {
	pr := r.proposal
	r.proposal = nil
	pr.timer.Stop()
	r.out = append(r.out, map[string]any{"type": "phone.approval.closed", "proposal_id": pr.id})
	d := Decision{ProposalID: pr.id, Session: pr.b.session, Approved: approved}
	if approved {
		d.Ref = newID()
		r.refs[d.Ref] = &approval{b: pr.b, expires: r.opts.Now().Add(r.opts.ApprovalTTL)}
	}
	r.decisions = append(r.decisions, d)
}

// DecideApproval records the user's tap on the approval card. Only the app's native approval UI
// calls it, and only while the app is visible and unlocked.
func (r *Registry) DecideApproval(proposalID string, approve bool) bool {
	r.mu.Lock()
	defer r.unlock()
	pr := r.proposal
	if pr == nil || pr.id != proposalID || !r.opts.Now().Before(pr.expires) {
		return false
	}
	if approve {
		s := r.sessions[pr.b.session]
		if !r.foreground() || s == nil || s.epoch != pr.b.epoch {
			r.closeProposalLocked(false)
			return false
		}
	}
	for ref, a := range r.refs {
		if !r.opts.Now().Before(a.expires) {
			delete(r.refs, ref)
		}
	}
	r.closeProposalLocked(approve)
	return true
}

func (r *Registry) startLocked(q *request) {
	r.active = q
	q.started = true
	s := r.sessions[q.p.Session]
	if s == nil || s.epoch != q.p.Epoch {
		r.finishLocked(q, Result{Outcome: Cancelled, Message: "the session's grants changed"}, "")
		return
	}
	if q.tool.Foreground && !r.foreground() {
		r.finishLocked(q, Result{Outcome: ForegroundRequired, Message: "ask the user to open mux"}, "")
		return
	}
	id := q.id
	q.timer = time.AfterFunc(q.deadline, func() {
		r.mu.Lock()
		defer r.unlock()
		if r.active != nil && r.active.id == id {
			r.finishLocked(r.active, Result{Outcome: Timeout, Message: "the device did not answer in time"}, "timeout")
		}
	})
	r.out = append(r.out, map[string]any{
		"type": "phone.request", "request_id": q.id, "session_id": q.p.Session, "tool": q.tool.Name,
		"args": q.args, "deadline_ms": q.deadline.Milliseconds(), "result_class": q.tool.Class,
	})
}

// finishLocked ends q with res. When q had reached the host and cancelReason is set, the host is
// told to stop and release what it holds.
func (r *Registry) finishLocked(q *request, res Result, cancelReason string) {
	if r.active == q {
		r.active = nil
		if q.timer != nil {
			q.timer.Stop()
		}
		if cancelReason != "" {
			r.out = append(r.out, map[string]any{"type": "phone.cancel", "request_id": q.id, "reason": cancelReason})
		}
	} else {
		found := false
		for i, w := range r.queue {
			if w == q {
				r.queue = append(r.queue[:i], r.queue[i+1:]...)
				found = true
				break
			}
		}
		if !found {
			return
		}
	}
	r.recordLocked(q.p.Session, q.tool.Name, res.Outcome)
	q.done <- res
	for r.active == nil && len(r.queue) > 0 {
		next := r.queue[0]
		r.queue = r.queue[1:]
		r.startLocked(next)
	}
}

// Complete is the host's answer to a phone.request. It returns false and changes nothing for an
// unknown, finished or expired request.
func (r *Registry) Complete(requestID string, outcome Outcome, raw json.RawMessage) bool {
	r.mu.Lock()
	defer r.unlock()
	q := r.active
	if q == nil || q.id != requestID {
		return false
	}
	if !hostOutcomes[outcome] {
		outcome = Unavailable
	}
	s := r.sessions[q.p.Session]
	if s == nil || s.epoch != q.p.Epoch {
		r.finishLocked(q, Result{Outcome: Cancelled, Message: "the session's grants changed"}, "")
		return true
	}
	if q.tool.Foreground && !r.foreground() {
		r.finishLocked(q, Result{Outcome: Cancelled, Message: "mux left the foreground"}, "")
		return true
	}
	res := Result{Outcome: outcome}
	if outcome == OK {
		res.Result = q.tool.filterResult(raw)
		if q.tool.fix != nil {
			q.tool.fix(q.args, res.Result)
		}
	}
	r.finishLocked(q, res, "")
	return true
}

func (r *Registry) record(sessionID, tool string, o Outcome) {
	r.mu.Lock()
	defer r.unlock()
	r.recordLocked(sessionID, tool, o)
}

func (r *Registry) recordLocked(sessionID, tool string, o Outcome) {
	if _, ok := byName[tool]; !ok {
		tool = "unknown"
	}
	r.audit = append(r.audit, AuditEntry{Time: r.opts.Now(), Session: sessionID, Tool: tool, Outcome: o})
	if len(r.audit) > maxAudit {
		r.audit = r.audit[len(r.audit)-maxAudit:]
	}
}

// Audit returns a copy of the recent audit entries, oldest first.
func (r *Registry) Audit() []AuditEntry {
	r.mu.Lock()
	defer r.unlock()
	return append([]AuditEntry(nil), r.audit...)
}
