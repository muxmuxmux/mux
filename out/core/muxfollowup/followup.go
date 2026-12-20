package muxfollowup

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"most/core/prompts"
)

// Limits (mux-ai.md "Limits and storage").
const (
	// MaxActive is the most active follow-ups on the device, across profiles.
	MaxActive = 50
	// MaxInstruction is the longest instruction, in characters.
	MaxInstruction = 1000
	// MaxAhead is how far ahead the first run may be.
	MaxAhead = 366 * 24 * time.Hour
	// LateAfter is how late a run must start to be labelled late.
	LateAfter = time.Minute
	// Retention is how long done and cancelled follow-ups are kept.
	Retention = 7 * 24 * time.Hour
)

// State is a follow-up's state.
type State string

const (
	StateActive    State = "active"
	StateDone      State = "done"
	StateCancelled State = "cancelled"
)

// Context names what the instruction refers to by ID only, never by content.
type Context struct {
	ConversationIDs []string `json:"conversation_ids,omitempty"`
	ItemIDs         []string `json:"item_ids,omitempty"`
	ThreadIDs       []string `json:"thread_ids,omitempty"`
}

func (c Context) empty() bool {
	return len(c.ConversationIDs) == 0 && len(c.ItemIDs) == 0 && len(c.ThreadIDs) == 0
}

// maxRefs bounds each context list, and maxRefLen each ID.
const (
	maxRefs   = 20
	maxRefLen = 200
)

func (c Context) validate() error {
	for _, l := range [][]string{c.ConversationIDs, c.ItemIDs, c.ThreadIDs} {
		if len(l) > maxRefs {
			return invalid("context_limit", map[string]any{"limit": maxRefs})
		}
		for _, id := range l {
			if id == "" || len(id) > maxRefLen || strings.ContainsFunc(id, unicode.IsSpace) {
				return invalid("context_requires_ids", nil)
			}
		}
	}
	return nil
}

// Followup is one scheduled follow-up.
type Followup struct {
	ID      string `json:"id"`
	Profile string `json:"profile_id"`
	// Instruction is an excerpt of the user's own message, in their own characters.
	Instruction string `json:"instruction"`
	// DueTS is the next run, Unix milliseconds.
	DueTS int64 `json:"due_ts"`
	// Zone is the IANA zone the follow-up was saved in; wall times are kept there.
	Zone string `json:"zone"`
	// Local is the wall time the user asked for, in Zone.
	Local       string  `json:"local"`
	Anchor      Anchor  `json:"anchor"`
	Repeat      *Repeat `json:"repeat,omitempty"`
	Context     Context `json:"context"`
	CreatedTurn string  `json:"-"`
	CreatedTS   int64   `json:"created_ts"`
	UpdatedTS   int64   `json:"updated_ts"`
	LastRunTS   int64   `json:"last_run_ts"`
	Runs        int     `json:"runs"`
	State       State   `json:"state"`
}

// View is a follow-up as lists show it: NextLocal is the next run's wall time in its zone.
type View struct {
	Followup
	NextLocal string `json:"next_local"`
	When      string `json:"when"`
	RRULE     string `json:"rrule,omitempty"`
}

// ViewOf describes f for lists, cards and tool results.
func ViewOf(f Followup) View {
	v := View{Followup: f, When: Describe(f)}
	if loc, err := time.LoadLocation(f.Zone); err == nil {
		v.NextLocal = time.UnixMilli(f.DueTS).In(loc).Format(WallLayout)
	}
	if f.Repeat != nil {
		v.RRULE = f.Repeat.RRULE()
	}
	return v
}

// When is a requested time: exactly one of InMinutes, Time (with an optional Date), or Repeat
// (with Time for its time of day unless it names its own).
type When struct {
	InMinutes *int    `json:"in_minutes,omitempty"`
	Date      string  `json:"date,omitempty"`
	Time      string  `json:"time,omitempty"`
	Repeat    *Repeat `json:"repeat,omitempty"`
}

func (w When) empty() bool {
	return w.InMinutes == nil && w.Date == "" && w.Time == "" && w.Repeat == nil
}

// Request is a follow-up as the model asks for it.
type Request struct {
	Instruction string   `json:"instruction,omitempty"`
	Context     *Context `json:"context,omitempty"`
	When
}

// ValidationError is a request the user or the model can fix; Msg says how.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func invalid(reason string, data map[string]any) error {
	if data == nil {
		data = map[string]any{}
	}
	data[reason] = true
	return &ValidationError{Msg: prompts.MustRender("muxai/scheduled/responses/validation.mustache", data)}
}

var errTooMany = invalid("active_limit", map[string]any{"limit": MaxActive})

// ErrNotUserWords is an instruction that is not an excerpt of the user's message.
var ErrNotUserWords = invalid("quote_user", nil)

// Event is a change the host shows as a card and publishes.
type Event struct {
	Kind     string // created, edited, cancelled
	Followup Followup
}

// Options configure a Service. DB is required.
type Options struct {
	DB  *sql.DB
	Now func() time.Time
	// Zone is the device's IANA time zone for new follow-ups; nil or empty is UTC.
	Zone func() string
	// Changed is told of every save, edit and cancel, after the write.
	Changed func(ctx context.Context, ev Event)
}

// Service keeps follow-ups.
type Service struct {
	o     Options
	store *sqlStore
}

// New returns a service.
func New(o Options) (*Service, error) {
	if o.DB == nil {
		return nil, errors.New("muxfollowup: DB is required")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{o: o, store: &sqlStore{db: o.DB}}, nil
}

// Zone is the device zone new follow-ups are saved in, and its location.
func (s *Service) Zone() (string, *time.Location) {
	name := ""
	if s.o.Zone != nil {
		name = s.o.Zone()
	}
	if loc, err := time.LoadLocation(name); err == nil && name != "" && name != "Local" {
		return name, loc
	}
	return "UTC", time.UTC
}

// NowLocal is the device's zone and its local time now, for lists.
func (s *Service) NowLocal() (zone, now string) {
	zone, loc := s.Zone()
	return zone, s.o.Now().In(loc).Format(WallLayout)
}

func newID() string {
	b := make([]byte, 9)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return "fu_" + hex.EncodeToString(b)
}

// BindInstruction returns the instruction to store for a requested one: an exact excerpt of the
// user's message, in the user's own characters. Whitespace runs count as one space and letter
// case may differ; surrounding quotes the model added are ignored. An empty request stores the
// whole message. Anything else is ErrNotUserWords, so the model can never write the instruction.
func BindInstruction(userText, requested string) (string, error) {
	user := []rune(strings.Join(strings.Fields(userText), " "))
	req := []rune(strings.Join(strings.Fields(strings.Trim(strings.TrimSpace(requested), "\"'“”‘’`")), " "))
	var out string
	if len(req) == 0 {
		out = string(user)
	} else {
		at := indexFold(user, req)
		if at < 0 {
			return "", ErrNotUserWords
		}
		out = string(user[at : at+len(req)])
	}
	if strings.TrimSpace(out) == "" {
		return "", invalid("instruction_empty", nil)
	}
	if utf8.RuneCountInString(out) > MaxInstruction {
		return "", invalid("instruction_limit", map[string]any{"limit": MaxInstruction})
	}
	return out, nil
}

// indexFold is the first rune index of needle in hay, comparing with Unicode case folding.
func indexFold(hay, needle []rune) int {
	for i := 0; i+len(needle) <= len(hay); i++ {
		ok := true
		for j, r := range needle {
			if !equalFold(hay[i+j], r) {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return -1
}

func equalFold(a, b rune) bool {
	if a == b {
		return true
	}
	return strings.EqualFold(string(a), string(b))
}

// checkText checks an instruction typed in the profile's edit form.
func checkText(text string) (string, error) {
	t := strings.TrimSpace(text)
	if t == "" {
		return "", invalid("instruction_empty", nil)
	}
	if utf8.RuneCountInString(t) > MaxInstruction {
		return "", invalid("instruction_limit", map[string]any{"limit": MaxInstruction})
	}
	return t, nil
}

// timing is a resolved schedule.
type timing struct {
	due    time.Time
	local  string
	anchor Anchor
	repeat *Repeat
}

// parseDate reads today, tomorrow or YYYY-MM-DD in loc at now.
func parseDate(s string, now time.Time, loc *time.Location) (y int, m time.Month, d int, err error) {
	local := now.In(loc)
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "today":
		return local.Year(), local.Month(), local.Day(), nil
	case "tomorrow":
		t := time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, time.UTC)
		return t.Year(), t.Month(), t.Day(), nil
	}
	t, perr := time.Parse(time.DateOnly, strings.TrimSpace(s))
	if perr != nil {
		return 0, 0, 0, invalid("invalid_date", nil)
	}
	return t.Year(), t.Month(), t.Day(), nil
}

// resolve turns a requested time into the next run, in loc at now.
func resolve(w When, now time.Time, loc *time.Location) (timing, error) {
	n := 0
	if w.InMinutes != nil {
		n++
	}
	if w.Repeat != nil {
		n++
	} else if w.Time != "" || w.Date != "" {
		n++
	}
	if n != 1 {
		return timing{}, invalid("choose_time_mode", nil)
	}
	var t timing
	switch {
	case w.InMinutes != nil:
		m := *w.InMinutes
		if m < 1 {
			return timing{}, invalid("minutes_positive", nil)
		}
		if time.Duration(m)*time.Minute > MaxAhead {
			return timing{}, invalid("within_year", nil)
		}
		t.due = now.Add(time.Duration(m) * time.Minute).Truncate(time.Second)
		t.local, t.anchor = t.due.In(loc).Format(WallLayout), AnchorInstant
	case w.Repeat != nil:
		r := *w.Repeat
		r.ByDay, r.ByHour, r.ByMinute = append([]string(nil), r.ByDay...), append([]int(nil), r.ByHour...), append([]int(nil), r.ByMinute...)
		if w.Time != "" {
			if len(r.ByHour) > 0 {
				return timing{}, invalid("conflicting_hour", nil)
			}
			h, m, err := ParseClock(w.Time)
			if err != nil {
				return timing{}, err
			}
			r.ByHour, r.ByMinute = []int{h}, []int{m}
		}
		r.Normalize()
		if err := r.Validate(); err != nil {
			return timing{}, err
		}
		after := now
		if w.Date != "" {
			y, mo, d, err := parseDate(w.Date, now, loc)
			if err != nil {
				return timing{}, err
			}
			if start := ResolveWall(y, mo, d, 0, 0, loc).Add(-time.Millisecond); start.After(after) {
				after = start
			}
		}
		t.due = r.Next(after, loc)
		if t.due.IsZero() {
			return timing{}, invalid("recurrence_ended", nil)
		}
		t.local, t.anchor, t.repeat = t.due.In(loc).Format(WallLayout), AnchorWall, &r
	default:
		if w.Time == "" {
			return timing{}, invalid("date_time_required", nil)
		}
		h, m, err := ParseClock(w.Time)
		if err != nil {
			return timing{}, err
		}
		date := w.Date
		if date == "" {
			date = "today"
		}
		y, mo, d, err := parseDate(date, now, loc)
		if err != nil {
			return timing{}, err
		}
		t.due = ResolveWall(y, mo, d, h, m, loc)
		if !t.due.After(now) {
			if w.Date != "" {
				return timing{}, invalid("past_time", nil)
			}
			// No date: the next time that clock time comes.
			next := time.Date(y, mo, d+1, 0, 0, 0, 0, time.UTC)
			y, mo, d = next.Year(), next.Month(), next.Day()
			t.due = ResolveWall(y, mo, d, h, m, loc)
		}
		t.local = fmt.Sprintf("%04d-%02d-%02dT%02d:%02d", y, mo, d, h, m)
		t.anchor = AnchorWall
	}
	if t.due.Sub(now) > MaxAhead {
		return timing{}, invalid("within_year", nil)
	}
	return t, nil
}

// Create saves a host-authorized follow-up.
func (s *Service) Create(ctx context.Context, profile, turnID, userText string, req Request) (Followup, error) {
	f, err := s.prepareCreate(profile, turnID, userText, req, s.o.Now())
	if err != nil {
		return Followup{}, err
	}
	return s.saveNew(ctx, f)
}

func (s *Service) prepareCreate(profile, turnID, userText string, req Request, at time.Time) (Followup, error) {
	if profile == "" {
		return Followup{}, invalid("profile_required", nil)
	}
	instruction, err := BindInstruction(userText, req.Instruction)
	if err != nil {
		return Followup{}, err
	}
	var refs Context
	if req.Context != nil {
		refs = *req.Context
		if err := refs.validate(); err != nil {
			return Followup{}, err
		}
	}
	zone, loc := s.Zone()
	t, err := resolve(req.When, at, loc)
	if err != nil {
		return Followup{}, err
	}
	return Followup{Profile: profile, Instruction: instruction, DueTS: t.due.UnixMilli(), Zone: zone,
		Local: t.local, Anchor: t.anchor, Repeat: t.repeat, Context: refs, CreatedTurn: turnID,
		State: StateActive}, nil
}

func (s *Service) saveNew(ctx context.Context, f Followup) (Followup, error) {
	now := s.o.Now().UnixMilli()
	if f.DueTS <= now {
		return Followup{}, invalid("reviewed_time_elapsed", nil)
	}
	f.ID, f.CreatedTS, f.UpdatedTS = newID(), now, now
	if err := s.store.insert(ctx, f, MaxActive); err != nil {
		return Followup{}, err
	}
	s.changed(ctx, "created", f)
	return f, nil
}

func (s *Service) changed(ctx context.Context, kind string, f Followup) {
	if s.o.Changed != nil {
		s.o.Changed(context.WithoutCancel(ctx), Event{Kind: kind, Followup: f})
	}
}

// Get returns a follow-up of profile.
func (s *Service) Get(ctx context.Context, profile, id string) (Followup, error) {
	f, err := s.store.get(ctx, id)
	if err != nil {
		return Followup{}, err
	}
	if f.Profile != profile {
		return Followup{}, ErrNotFound
	}
	return f, nil
}

// List returns profile's active follow-ups by next run.
func (s *Service) List(ctx context.Context, profile string) ([]Followup, error) {
	return s.store.query(ctx, `profile = ? AND state = ? ORDER BY due_ts, id`, profile, StateActive)
}

// Edit is a change to a follow-up. A nil Instruction keeps the text; an empty When keeps the time.
type Edit struct {
	Instruction *string
	When        When
}

// EditFromProfile applies the user's edit from the mux profile's Scheduled section: the text is
// what they typed there.
func (s *Service) EditFromProfile(ctx context.Context, profile, id string, e Edit) (Followup, error) {
	if e.Instruction != nil {
		text, err := checkText(*e.Instruction)
		if err != nil {
			return Followup{}, err
		}
		e.Instruction = &text
	}
	return s.edit(ctx, profile, id, e)
}

func (s *Service) edit(ctx context.Context, profile, id string, e Edit) (Followup, error) {
	cur, err := s.Get(ctx, profile, id)
	if err != nil {
		return Followup{}, err
	}
	next, err := prepareEdit(cur, e, s.o.Now())
	if err != nil {
		return Followup{}, err
	}
	return s.saveChange(ctx, cur, next, "edited")
}

func prepareEdit(cur Followup, e Edit, at time.Time) (Followup, error) {
	if cur.State != StateActive {
		return Followup{}, invalid("inactive", map[string]any{"state": cur.State})
	}
	next := cur
	if e.Instruction != nil {
		next.Instruction = *e.Instruction
	}
	if !e.When.empty() {
		// An edit keeps the follow-up's zone (mux-ai.md "Times, time zones and daylight saving").
		loc, err := time.LoadLocation(cur.Zone)
		if err != nil {
			return Followup{}, err
		}
		w := e.When
		if cur.Repeat != nil && w.Repeat == nil {
			if w.Date != "" || w.InMinutes != nil {
				return Followup{}, invalid("recurrence_date", nil)
			}
			// A new time of day for the same days.
			r := *cur.Repeat
			r.ByHour, r.ByMinute = nil, nil
			w.Repeat = &r
		}
		t, err := resolve(w, at, loc)
		if err != nil {
			return Followup{}, err
		}
		next.DueTS, next.Local, next.Anchor, next.Repeat = t.due.UnixMilli(), t.local, t.anchor, t.repeat
		if e.When.Repeat != nil {
			next.Runs = 0
		}
	}
	return next, nil
}

func (s *Service) saveChange(ctx context.Context, before, next Followup, kind string) (Followup, error) {
	next.UpdatedTS = s.o.Now().UnixMilli()
	if err := s.store.update(ctx, next, before); err != nil {
		return Followup{}, err
	}
	s.changed(ctx, kind, next)
	return next, nil
}

// Cancel cancels an active follow-up of profile.
func (s *Service) Cancel(ctx context.Context, profile, id string) (Followup, error) {
	cur, err := s.Get(ctx, profile, id)
	if err != nil {
		return Followup{}, err
	}
	if cur.State != StateActive {
		return Followup{}, invalid("inactive", map[string]any{"state": cur.State})
	}
	next := cur
	next.State = StateCancelled
	return s.saveChange(ctx, cur, next, "cancelled")
}

// NextDue is the earliest active follow-up's due time, 0 for none.
func (s *Service) NextDue(ctx context.Context) (int64, error) { return s.store.nextDue(ctx) }

// Run is one claimed run: the follow-up as it was due, when it was due, when it ran, and the
// follow-up after the claim (its next occurrence, or done).
type Run struct {
	Followup  Followup
	Scheduled time.Time
	RanAt     time.Time
	Late      bool
	After     Followup
}

// Claim takes every due follow-up for one run each. In one write per follow-up it moves a
// recurring one to its first occurrence after now, so missed occurrences are never replayed, or
// marks it done; a one-time follow-up is done. A run is claimed at most once, even when the alarm
// and the timer fire together, and is never retried.
func (s *Service) Claim(ctx context.Context) ([]Run, error) {
	now := s.o.Now()
	due, err := s.store.query(ctx, `state = ? AND due_ts <= ? ORDER BY due_ts, id`, StateActive, now.UnixMilli())
	if err != nil {
		return nil, err
	}
	var out []Run
	for _, f := range due {
		after := f
		after.Runs++
		after.LastRunTS, after.UpdatedTS = now.UnixMilli(), now.UnixMilli()
		after.State = StateDone
		if f.Repeat != nil && (f.Repeat.Count == 0 || after.Runs < f.Repeat.Count) {
			if loc, err := time.LoadLocation(f.Zone); err == nil {
				if next := f.Repeat.Next(now, loc); !next.IsZero() {
					after.DueTS, after.State = next.UnixMilli(), StateActive
				}
			}
		}
		if err := s.store.update(ctx, after, f); errors.Is(err, ErrConflict) {
			continue // another wake-up claimed it, or the user changed it
		} else if err != nil {
			return out, err
		}
		sched := time.UnixMilli(f.DueTS)
		out = append(out, Run{Followup: f, Scheduled: sched, RanAt: now, Late: now.Sub(sched) > LateAfter, After: after})
	}
	return out, nil
}

// Prune deletes done and cancelled follow-ups older than Retention.
func (s *Service) Prune(ctx context.Context) error {
	return s.store.prune(ctx, s.o.Now().Add(-Retention).UnixMilli())
}

// LateLabel is the due card's late line: "Scheduled for 09:00, ran at 09:42", with dates when the
// run is on another day. Times are in the follow-up's zone.
func LateLabel(r Run) string {
	loc, err := time.LoadLocation(r.Followup.Zone)
	if err != nil {
		loc = time.UTC
	}
	s, a := r.Scheduled.In(loc), r.RanAt.In(loc)
	layout := "15:04"
	if s.Format(time.DateOnly) != a.Format(time.DateOnly) {
		layout = "Mon, Jan 2 15:04"
	}
	return fmt.Sprintf("Scheduled for %s, ran at %s", s.Format(layout), a.Format(layout))
}
