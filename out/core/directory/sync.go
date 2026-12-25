package directory

import (
	"context"
	"encoding/json"
	"hash/fnv"
	"maps"
	"sync"
	"time"

	"most/core/store"
)

// Sync runs directory passes (directory.md "Sync modes", "Scheduler"): one page per step, saved
// after every page so a pass resumes across restarts, a full pass about weekly per account, and
// triggered steps bounded by each network's minimum interval and daily budget.
type Sync struct {
	Store *store.Store
	// Targets lists the logged-in accounts.
	Targets func() []Target
	// Ready reports whether an account may make a directory request now: connected, not
	// backfilling, and not right after its connect or the user's last send (directory.md "Chat
	// first"). nil means always.
	Ready func(accountID string) bool
	// Imported is called after a page is written, so people grouping can be recomputed once.
	Imported func()
	Now      func() time.Time
	// Location is the device's time zone, for the daily budgets; nil means time.Local.
	Location func() *time.Location
	// Gate says whether a history job may run now: the user's switch and pause, and the device
	// (directory.md "History pass"). nil means always.
	Gate func(j RosterJob, now time.Time) bool

	mu      sync.Mutex // one step at a time
	running map[string]bool
	// passes counts the RunDue calls in flight.
	passes int
}

func (s *Sync) now() time.Time {
	if s.Now != nil {
		return inZone(s.Now(), s.Location)
	}
	return inZone(time.Now(), s.Location)
}

// jitter spreads an account's weekly pass by up to Jitter, the same for the account every week.
func jitter(accountID string) time.Duration {
	h := fnv.New32a()
	_, _ = h.Write([]byte(accountID))
	// The hash has 32 bits, so it picks a second of the window, not a nanosecond.
	return time.Duration(int64(h.Sum32())%int64(2*Jitter/time.Second))*time.Second - Jitter
}

// due is when an account's next scheduled step may run, or 0 for none.
func (s *Sync) due(t Target, st *State, now time.Time) int64 {
	if !t.CanList() || st.Mode == ModeOff {
		return 0
	}
	if st.FinishPending {
		return st.NextTS
	}
	p := PolicyOf(t.Network())
	var next int64
	switch {
	case st.PassOpen:
		// An open pass with no saved next step was interrupted during its first page; it resumes now.
		next = st.NextTS
		if next == 0 {
			next = now.UnixMilli()
		}
	case st.Mode == ModeWeekly && st.LastFull == 0:
		next = now.UnixMilli()
	case st.Mode == ModeWeekly:
		next = time.UnixMilli(st.LastFull).Add(Weekly + jitter(t.AccountID())).UnixMilli()
	default:
		return 0
	}
	if st.Mode == ModeWeekly {
		next = max(next, st.NextTS)
	}
	if st.BackoffUntil > next {
		next = st.BackoffUntil
	}
	if !p.Local && p.DirectoryDay > 0 && st.UsedToday(now, "directory") >= p.DirectoryDay {
		next = max(next, nextDay(now))
	}
	return next
}

// NextDue is the earliest scheduled step over all accounts, or 0 when none is scheduled. A step
// that is already due is left out while a RunDue pass is running, which reaches every due account,
// and while a request is in flight on its network, which it has to wait for: both end by saving the
// accounts' next steps, so reporting them as due now would only make the caller spin.
func (s *Sync) NextDue(ctx context.Context) int64 {
	now := s.now()
	s.mu.Lock()
	pass, busy := s.passes > 0, maps.Clone(s.running)
	s.mu.Unlock()
	var best int64
	for _, t := range s.targets() {
		st, err := LoadState(ctx, s.Store, t.AccountID(), t.Network())
		if err != nil {
			continue
		}
		covered := pass || busy[t.Network()]
		for _, d := range [2]int64{s.due(t, st, now), s.rosterNextDue(t, st, now)} {
			if d <= 0 || (covered && d <= now.UnixMilli()) {
				continue
			}
			if best == 0 || d < best {
				best = d
			}
		}
	}
	return best
}

func (s *Sync) targets() []Target {
	if s.Targets == nil {
		return nil
	}
	return s.Targets()
}

// RunDue runs one step of every account whose step is due. It reports how many steps ran.
func (s *Sync) RunDue(ctx context.Context) int {
	s.mu.Lock()
	s.passes++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.passes--
		s.mu.Unlock()
	}()
	now := s.now()
	ran := 0
	for _, t := range s.targets() {
		st, err := LoadState(ctx, s.Store, t.AccountID(), t.Network())
		if err != nil {
			continue
		}
		if d := s.due(t, st, now); d > 0 && d <= now.UnixMilli() {
			if s.step(ctx, t, false) {
				ran++
			}
		}
		ran += s.runRosters(ctx, t)
	}
	return ran
}

// Trigger runs one step for each account (or only accountID) that a user action may refresh
// (directory.md "Triggers"): not off, outside backoff, within the day's budget, and at least the
// network's minimum interval after its last step. kind names the trigger, for the caller's logs.
func (s *Sync) Trigger(ctx context.Context, kind, accountID string) int {
	ran := 0
	for _, t := range s.targets() {
		if accountID != "" && t.AccountID() != accountID {
			continue
		}
		if !t.CanList() {
			continue
		}
		if s.step(ctx, t, true) {
			ran++
		}
	}
	return ran
}

// step runs one page for an account. A triggered step also needs the minimum interval since the
// last step. It reports whether a page or pending local finalization was attempted.
func (s *Sync) step(ctx context.Context, t Target, triggered bool) bool {
	s.mu.Lock()
	if s.running == nil {
		s.running = map[string]bool{}
	}
	if s.running[t.Network()] {
		s.mu.Unlock()
		return false // one directory request per network at a time
	}
	s.running[t.Network()] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.running, t.Network())
		s.mu.Unlock()
	}()

	now := s.now()
	p := PolicyOf(t.Network())
	st := s.openStep(ctx, t, p, now, triggered)
	if st == nil {
		return false
	}
	if st.FinishPending {
		s.finalize(ctx, t, st.Gen, now)
		return true
	}

	callCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	page, err := t.ListPage(callCtx, st.Cursor, p.PageSize)
	cancel()
	now = s.now()
	if err != nil {
		s.updateStep(ctx, t, st, func(st *State) {
			st.Fail(now, err)
			if !st.BackingOff(now) {
				st.NextTS = now.Add(max(p.PagePause, 10*time.Minute)).UnixMilli()
			}
		})
		return true
	}
	if s.stateOf(ctx, t, st) == nil {
		return true
	}
	des := make([]store.DirectoryEntry, len(page.Entries))
	for i, e := range page.Entries {
		des[i] = e.DirectoryEntry
	}
	if _, err = s.Store.ImportIdentities(ctx, t.AccountID(), store.OriginDirectory, st.Gen, des); err != nil {
		s.updateStep(ctx, t, st, func(st *State) {
			st.Succeed(now)
			st.LastError = err.Error()
			st.NextTS = now.Add(max(p.PagePause, 10*time.Minute)).UnixMilli()
		})
		return true
	}
	complete := page.Completion == PageComplete && page.Next == ""
	saved := s.updateStep(ctx, t, st, func(st *State) {
		st.Succeed(now)
		st.PassSeen += len(page.Entries)
		switch {
		case complete:
			st.FinishPending, st.NextTS = true, now.UnixMilli()
		case page.Completion == PageContinues && page.Next != "" && page.Next != st.Cursor:
			st.Cursor, st.NextTS = page.Next, now.Add(p.PagePause).UnixMilli()
		case page.Completion == PageCapped:
			st.PassOpen, st.Cursor = false, ""
			st.LastError = "Contact list reached the safety limit"
			st.NextTS = now.Add(Weekly + jitter(t.AccountID())).UnixMilli()
		default:
			st.PassOpen, st.Cursor = false, ""
			st.LastError = "Contact list was incomplete"
			st.NextTS = now.Add(Weekly + jitter(t.AccountID())).UnixMilli()
		}
	})
	if complete && saved {
		s.finalize(ctx, t, st.Gen, now)
	} else if s.Imported != nil && len(page.Entries) > 0 {
		s.Imported()
	}
	return true
}

// openStep saves that a step of the account starts and returns the state it starts from, or nil when
// none may run now. A state with FinishPending needs only its local finalization.
func (s *Sync) openStep(ctx context.Context, t Target, p Policy, now time.Time, triggered bool) *State {
	stateMu.Lock()
	defer stateMu.Unlock()
	st, err := LoadState(ctx, s.Store, t.AccountID(), t.Network())
	if err != nil || st.Mode == ModeOff {
		return nil
	}
	if st.FinishPending {
		if now.UnixMilli() < st.NextTS {
			return nil
		}
		return st
	}
	if st.BackingOff(now) {
		return nil
	}
	if !p.Local && p.DirectoryDay > 0 && st.UsedToday(now, "directory") >= p.DirectoryDay {
		return nil
	}
	if triggered && now.UnixMilli()-st.Triggers["step"] < p.TriggerMinGap.Milliseconds() {
		return nil
	}
	if s.Ready != nil && !s.Ready(t.AccountID()) {
		if !triggered {
			st.NextTS = now.Add(2 * time.Minute).UnixMilli()
			if !st.PassOpen {
				st.PassOpen, st.Cursor = true, ""
				st.Gen++
				st.PassStarted, st.PassSeen = now.UnixMilli(), 0
			}
			_ = st.Save(ctx, s.Store, t.AccountID())
		}
		return nil
	}
	if !st.PassOpen {
		st.Gen++
		st.PassOpen, st.Cursor, st.PassStarted, st.PassSeen = true, "", now.UnixMilli(), 0
	}
	st.Triggers["step"] = now.UnixMilli()
	if !p.Local {
		st.use(now, "directory")
	}
	if st.Save(ctx, s.Store, t.AccountID()) != nil {
		return nil
	}
	return st
}

// stateOf loads the account's state while the pass that step belongs to is still open where the step
// left it, or nil.
func (s *Sync) stateOf(ctx context.Context, t Target, step *State) *State {
	st, err := LoadState(ctx, s.Store, t.AccountID(), t.Network())
	if err != nil || st.Mode == ModeOff || !st.PassOpen || st.Gen != step.Gen || st.Cursor != step.Cursor {
		return nil
	}
	return st
}

// updateStep applies change to the state that stateOf loads and reports whether it was saved.
func (s *Sync) updateStep(ctx context.Context, t Target, step *State, change func(*State)) bool {
	stateMu.Lock()
	defer stateMu.Unlock()
	st := s.stateOf(ctx, t, step)
	if st == nil {
		return false
	}
	change(st)
	return st.Save(ctx, s.Store, t.AccountID()) == nil
}

func (s *Sync) finalize(ctx context.Context, t Target, gen int64, now time.Time) {
	if s.commitPass(ctx, t, gen, now) && s.Imported != nil {
		s.Imported()
	}
}

// commitPass closes the finished pass gen and removes what it did not see. It reports success.
func (s *Sync) commitPass(ctx context.Context, t Target, gen int64, now time.Time) bool {
	stateMu.Lock()
	defer stateMu.Unlock()
	st, err := LoadState(ctx, s.Store, t.AccountID(), t.Network())
	if err != nil || !st.FinishPending || st.Gen != gen {
		return false
	}
	completed := *st
	if completed.LastError == "Contact sync could not finish saving" {
		completed.LastError = ""
	}
	completed.PassOpen, completed.FinishPending, completed.Cursor = false, false, ""
	completed.LastFull, completed.Count, completed.NextTS = now.UnixMilli(), st.PassSeen, 0
	before, _ := json.Marshal(st)
	after, _ := json.Marshal(&completed)
	if err := s.Store.CommitDirectoryPass(ctx, t.AccountID(), gen, stateKey, string(before), string(after)); err != nil {
		st.LastError = "Contact sync could not finish saving"
		st.NextTS = now.Add(10 * time.Minute).UnixMilli()
		_ = st.Save(ctx, s.Store, t.AccountID())
		return false
	}
	return true
}

// SetMode changes an account's sync mode. Turning it off closes an open pass without removing
// anything.
func SetMode(ctx context.Context, st *store.Store, t Target, mode string) (*State, error) {
	return SetModeFor(ctx, st, t.AccountID(), t.Network(), mode)
}

// SetModeFor is SetMode for an account that need not be logged in right now.
func SetModeFor(ctx context.Context, st *store.Store, accountID, network, mode string) (*State, error) {
	stateMu.Lock()
	defer stateMu.Unlock()
	s, err := LoadState(ctx, st, accountID, network)
	if err != nil {
		return nil, err
	}
	s.Mode = mode
	s.Notice = ""
	if mode == ModeOff {
		s.PassOpen, s.FinishPending, s.Cursor, s.NextTS = false, false, "", 0
	}
	return s, s.Save(ctx, st, accountID)
}
