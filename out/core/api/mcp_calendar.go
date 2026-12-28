package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"most/core/prompts"
	"most/core/sources/devicecalendar"
	"most/core/store"
	tb "most/core/toolbroker"
)

// Calendar reads for MCP (mcp-server.md "Tool catalog"). Events are the synced device and feed
// calendars Core already holds; reads are bounded to a range and never change RSVP or reminders.

const (
	mcpCalendarMaxRange = 92 * 24 * time.Hour
	mcpCalendarScan     = 5000
)

// calendarRef names a calendar as "<account ID>|<calendar ID>".
func calendarRef(accountID, calendarID string) string { return accountID + "|" + calendarID }

// calendarEvent reports whether an event conversation is inside the calendar grant.
func (s *mcpScope) calendarEvent(conv *store.Conversation) bool {
	return conv != nil && conv.Kind == store.ConversationKindEvent && s.call.Grant.HasScope(tb.ScopeCalendar) &&
		!strings.HasPrefix(conv.Network, MuxAINetwork) && s.call.AccountAllowed(conv.Network, conv.AccountID) &&
		s.members.In(conv, s.call.Profile)
}

func (c *Core) registerMuxCalendarReadTools(b *tb.Broker) {
	listCalendarsPrompt := prompts.MustTool("mux__list_calendars")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.list_calendars", Group: tb.GroupRead, Title: "List calendars", Scopes: []tb.Scope{tb.ScopeCalendar}, Annotations: readOnly,
		Description: listCalendarsPrompt.Description,
		Input:       listCalendarsPrompt.Input,
		Run:         c.mcpListCalendars,
	})
	listCalendarEventsPrompt := prompts.MustTool("mux__list_calendar_events")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.list_calendar_events", Group: tb.GroupRead, Title: "List calendar events", Scopes: []tb.Scope{tb.ScopeCalendar}, Annotations: readOnly,
		Description: listCalendarEventsPrompt.Description,
		Input:       listCalendarEventsPrompt.Input,
		Run:         c.mcpListCalendarEvents,
	})
	getCalendarEventPrompt := prompts.MustTool("mux__get_calendar_event")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.get_calendar_event", Group: tb.GroupRead, Title: "Get calendar event", Scopes: []tb.Scope{tb.ScopeCalendar}, Annotations: readOnly,
		Description: getCalendarEventPrompt.Description,
		Input:       getCalendarEventPrompt.Input,
		Run:         c.mcpGetCalendarEvent,
	})
}

func eventPayload(it *store.Item) (devicecalendar.Payload, bool) {
	var p devicecalendar.Payload
	if it == nil || it.Kind != "event" || json.Unmarshal(it.Payload, &p) != nil {
		return p, false
	}
	return p, true
}

// scopedEvents lists event occurrences in [from, to) inside the grant. cut reports that the scan
// stopped at its bound, so later occurrences may be missing.
func (c *Core) scopedEvents(ctx context.Context, s *mcpScope, from, to int64) (out []*store.EventEntry, convs map[int64]*store.Conversation, cut bool, err error) {
	entries, err := c.reads.EventsBetween(ctx, from, to, mcpCalendarScan)
	if err != nil {
		return nil, nil, false, mcpToolFailure("shared/calendar", tb.ErrTemporarilyUnavailable, "calendars_are_unavailable", nil)
	}
	convs = map[int64]*store.Conversation{}
	for _, e := range entries {
		cv, seen := convs[e.Item.ConversationID]
		if !seen {
			cv, _ = c.reads.GetConversation(ctx, e.Item.ConversationID)
			if !s.calendarEvent(cv) {
				cv = nil
			}
			convs[e.Item.ConversationID] = cv
		}
		if cv != nil {
			out = append(out, e)
		}
	}
	return out, convs, len(entries) >= mcpCalendarScan, nil
}

func (c *Core) mcpListCalendars(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID string `json:"profile_id"`
		AccountID string `json:"account_id"`
		tb.Page
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	now := c.now()
	entries, convs, cut, err := c.scopedEvents(ctx, s, now.Add(-30*24*time.Hour).UnixMilli(), now.Add(365*24*time.Hour).UnixMilli())
	if err != nil {
		return nil, err
	}
	type cal struct {
		Ref       string `json:"calendar_ref"`
		AccountID string `json:"account_id"`
		Network   string `json:"network"`
		Events    int    `json:"events_in_window"`
		Writable  bool   `json:"writable"`
		name      string
	}
	byRef := map[string]*cal{}
	calendars, network, err := c.scopedDeviceCalendars(call)
	if err != nil {
		return nil, err
	}
	for _, entry := range calendars {
		if !entry.Shown || (in.AccountID != "" && entry.AccountID != in.AccountID) {
			continue
		}
		ref := calendarRef(entry.AccountID, entry.ID)
		byRef[ref] = &cal{Ref: ref, AccountID: entry.AccountID, Network: network, Writable: entry.Writable, name: entry.Name}
	}
	for _, e := range entries {
		p, ok := eventPayload(e.Item)
		cv := convs[e.Item.ConversationID]
		if !ok || cv == nil || (in.AccountID != "" && cv.AccountID != in.AccountID) {
			continue
		}
		ref := calendarRef(cv.AccountID, p.CalendarID)
		if byRef[ref] == nil {
			byRef[ref] = &cal{Ref: ref, AccountID: cv.AccountID, Network: cv.Network, name: p.Calendar}
		}
		byRef[ref].Events++
	}
	cals := make([]*cal, 0, len(byRef))
	for _, v := range byRef {
		cals = append(cals, v)
	}
	sort.Slice(cals, func(i, j int) bool { return cals[i].Ref < cals[j].Ref })
	skip := 0
	if in.Cursor != "" {
		if err := call.OpenCursor(in.Cursor, &skip); err != nil {
			return nil, err
		}
	}
	cals = cals[min(skip, len(cals)):]
	r := &tb.Result{Truncated: cut}
	if len(cals) > in.Size() {
		cals = cals[:in.Size()]
		if r.NextCursor, err = call.SealCursor(skip + len(cals)); err != nil {
			return nil, err
		}
	}
	for _, v := range cals {
		r.Records = append(r.Records, tb.Record{Trust: tb.TrustUntrusted, Kind: "calendar", NetworkID: v.Network,
			SourceAccountID: v.AccountID, ProfileID: call.Profile, ItemID: v.Ref, Subject: v.name})
	}
	return r, mcpToolData(r, "mux__list_calendars", "success", map[string]any{"calendars": cals})
}

func parseRFC3339(s, field string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return t, mcpToolFailure("shared/calendar", tb.ErrInvalidArgument, "invalid_time", map[string]any{"field": field})
	}
	return t, nil
}

// calendarWeekStart is the first day of the "this_week" range. Core does not know the user's
// locale, so weeks run Monday to Monday (ISO 8601), as mux-ai.md documents.
const calendarWeekStart = time.Monday

// calendarWhen is a named range in loc, from local midnight to local midnight, so a day with a
// daylight-saving change is 23 or 25 hours long.
func calendarWhen(when string, now time.Time, loc *time.Location) (time.Time, time.Time, error) {
	n := now.In(loc)
	day := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc)
	switch when {
	case "today":
		return day, day.AddDate(0, 0, 1), nil
	case "tomorrow":
		return day.AddDate(0, 0, 1), day.AddDate(0, 0, 2), nil
	case "this_week":
		back := (int(day.Weekday()) - int(calendarWeekStart) + 7) % 7
		from := day.AddDate(0, 0, -back)
		return from, from.AddDate(0, 0, 7), nil
	}
	return time.Time{}, time.Time{}, mcpToolFailure("mux__list_calendar_events", tb.ErrInvalidArgument, "invalid_relative_date", nil)
}

// eventTimes is an occurrence's start and end in loc. An all-day event keeps its own date: its
// midnight in the zone it was stored in becomes the same date's midnight in loc.
func eventTimes(p devicecalendar.Payload, loc *time.Location) (time.Time, time.Time) {
	start, end := time.UnixMilli(p.Start).In(loc), time.UnixMilli(p.End).In(loc)
	if p.AllDay {
		src := time.UTC
		if z, err := time.LoadLocation(p.TZ); err == nil && p.TZ != "" {
			src = z
		}
		rebase := func(ms int64) time.Time {
			t := time.UnixMilli(ms).In(src)
			return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, loc)
		}
		start, end = rebase(p.Start), rebase(p.End)
	}
	return start, end
}

// calendarAccounts names the account a calendar belongs to, for the model to cite: the device
// calendar's own account (alice@example.com), else the Mux account's label.
type calendarAccounts struct {
	c     *Core
	ctx   context.Context
	cals  map[string][]devicecalendar.Calendar
	names map[string]string
}

func (c *Core) newCalendarAccounts(ctx context.Context) *calendarAccounts {
	return &calendarAccounts{c: c, ctx: ctx, cals: map[string][]devicecalendar.Calendar{}, names: map[string]string{}}
}

func (a *calendarAccounts) name(cv *store.Conversation, calendarID string) string {
	ref := calendarRef(cv.AccountID, calendarID)
	if n, ok := a.names[ref]; ok {
		return n
	}
	cals, ok := a.cals[cv.Network]
	if !ok {
		cals = a.c.deviceCalendars(a.ctx, cv.Network)
		a.cals[cv.Network] = cals
	}
	n := ""
	for _, k := range cals {
		if k.ID == calendarID && devicecalendar.AccountID(cv.Network, k.AccountType, k.AccountName) == cv.AccountID {
			n = k.DisplayAccountLabel(cv.Network)
		}
	}
	if n == "" && a.c.reads != nil {
		n = accountPrefsIn(a.ctx, a.c.reads, cv.AccountID).Label
		if n == "" {
			if acct, err := a.c.reads.GetAccount(a.ctx, cv.AccountID); err == nil && acct != nil {
				n = acct.RemoteName
			}
		}
	}
	a.names[ref] = n
	return n
}

func (c *Core) eventRecord(e *store.Item, cv *store.Conversation, p devicecalendar.Payload, profile, account string, attendees bool) tb.Record {
	start, end := eventTimes(p, c.location())
	fields := map[string]any{"calendar_ref": calendarRef(cv.AccountID, p.CalendarID), "event_ref": idStr(e.ID),
		"calendar": p.Calendar, "account_id": cv.AccountID,
		"start": start.Format(time.RFC3339), "end": end.Format(time.RFC3339),
		"all_day": p.AllDay, "tz": p.TZ, "location": p.Location, "cancelled": p.Cancelled, "recurring": p.Recurring,
		"self_status": p.SelfStatus, "organized_by_me": p.FromMe, "attendee_count": len(p.Attendees)}
	if account != "" {
		fields["calendar_account"] = account
	}
	if p.JoinURL != "" {
		fields["join_url"] = p.JoinURL
	}
	if attendees {
		people := make([]map[string]string, 0, len(p.Attendees)+1)
		if p.Organizer != nil {
			people = append(people, map[string]string{"name": p.Organizer.Name, "email": p.Organizer.Email, "role": "organizer"})
		}
		for _, a := range p.Attendees {
			people = append(people, map[string]string{"name": a.Name, "email": a.Email, "status": a.Status})
		}
		fields["attendees"] = people
	}
	raw, _ := json.Marshal(fields)
	body, cut := clip(p.Description, mcpBodyMax)
	return tb.Record{Trust: tb.TrustUntrusted, Kind: "event", NetworkID: cv.Network, SourceAccountID: cv.AccountID,
		ProfileID: profile, ConversationID: idStr(cv.ID), ItemID: idStr(e.ID), Time: start.UnixMilli(), Subject: p.Title,
		Body: body, BodyTruncated: cut, Fields: raw}
}

// calendarSlack widens the store scan around a range, so an all-day event stored at another
// zone's midnight is still found and then placed on its own date.
const calendarSlack = 26 * time.Hour

func (c *Core) mcpListCalendarEvents(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID   string `json:"profile_id"`
		CalendarRef string `json:"calendar_ref"`
		When        string `json:"when"`
		Start       string `json:"start"`
		End         string `json:"end"`
		Query       string `json:"query"`
		tb.Page
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	loc := c.location()
	var start, end time.Time
	var err error
	switch {
	case in.When != "" && (in.Start != "" || in.End != ""):
		return nil, mcpToolFailure("mux__list_calendar_events", tb.ErrInvalidArgument, "conflicting_date_range", nil)
	case in.When != "":
		if start, end, err = calendarWhen(in.When, c.now(), loc); err != nil {
			return nil, err
		}
	case in.Start == "" || in.End == "":
		return nil, mcpToolFailure("mux__list_calendar_events", tb.ErrInvalidArgument, "missing_date_range", nil)
	default:
		if start, err = parseRFC3339(in.Start, "start"); err != nil {
			return nil, err
		}
		if end, err = parseRFC3339(in.End, "end"); err != nil {
			return nil, err
		}
	}
	if !end.After(start) || end.Sub(start) > mcpCalendarMaxRange {
		return nil, mcpToolFailure("mux__list_calendar_events", tb.ErrInvalidArgument, "invalid_date_range", nil)
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	skip := 0
	if in.Cursor != "" {
		if err := call.OpenCursor(in.Cursor, &skip); err != nil {
			return nil, err
		}
	}
	entries, convs, cut, err := c.scopedEvents(ctx, s, start.Add(-calendarSlack).UnixMilli(), end.Add(calendarSlack).UnixMilli())
	if err != nil {
		return nil, err
	}
	if in.CalendarRef != "" && !c.knownCalendar(ctx, s, entries, convs, in.CalendarRef) {
		return nil, mcpToolFailure("mux__list_calendar_events", tb.ErrInvalidArgument, "unknown_calendar_reference", nil)
	}
	type hit struct {
		e     *store.EventEntry
		p     devicecalendar.Payload
		cv    *store.Conversation
		start time.Time
	}
	q := strings.ToLower(strings.TrimSpace(in.Query))
	var hits []hit
	for _, e := range entries {
		p, ok := eventPayload(e.Item)
		cv := convs[e.Item.ConversationID]
		if !ok || cv == nil || (in.CalendarRef != "" && calendarRef(cv.AccountID, p.CalendarID) != in.CalendarRef) {
			continue
		}
		at, _ := eventTimes(p, loc)
		if at.Before(start) || !at.Before(end) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(p.Title+" "+p.Location+" "+p.Description), q) {
			continue
		}
		hits = append(hits, hit{e: e, p: p, cv: cv, start: at})
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].start.Before(hits[j].start) })
	accts := c.newCalendarAccounts(ctx)
	r := &tb.Result{}
	for i, h := range hits {
		if i < skip {
			continue
		}
		if len(r.Records) == in.Size() {
			if r.NextCursor, err = call.SealCursor(skip + len(r.Records)); err != nil {
				return nil, err
			}
			break
		}
		r.Records = append(r.Records, c.muxAIItemLink(ctx, call,
			c.eventRecord(h.e.Item, h.cv, h.p, call.Profile, accts.name(h.cv, h.p.CalendarID), false), h.cv, h.e.Item))
	}
	r.Truncated = cut
	return r, mcpToolData(r, "mux__list_calendar_events", "success", map[string]any{"count": len(r.Records), "range_end": end.In(loc).Format(time.RFC3339), "range_start": start.In(loc).Format(time.RFC3339), "time_zone": zoneName(loc)})
}

// knownCalendar reports whether ref names a calendar mux.list_calendars can list for this scope:
// a visible device calendar or one with a granted event in the range just read or list window.
func (c *Core) knownCalendar(ctx context.Context, s *mcpScope, entries []*store.EventEntry, convs map[int64]*store.Conversation, ref string) bool {
	has := func(entries []*store.EventEntry, convs map[int64]*store.Conversation) bool {
		for _, e := range entries {
			p, ok := eventPayload(e.Item)
			if cv := convs[e.Item.ConversationID]; ok && cv != nil && calendarRef(cv.AccountID, p.CalendarID) == ref {
				return true
			}
		}
		return false
	}
	if has(entries, convs) {
		return true
	}
	calendars, _, _ := c.scopedDeviceCalendars(s.call)
	for _, cal := range calendars {
		if cal.Shown && calendarRef(cal.AccountID, cal.ID) == ref {
			return true
		}
	}
	now := c.now()
	all, allConvs, _, err := c.scopedEvents(ctx, s, now.Add(-30*24*time.Hour).UnixMilli(), now.Add(365*24*time.Hour).UnixMilli())
	return err == nil && has(all, allConvs)
}

func (c *Core) mcpGetCalendarEvent(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID   string `json:"profile_id"`
		CalendarRef string `json:"calendar_ref"`
		EventRef    string `json:"event_ref"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	id, err := parseID(in.EventRef, "event")
	if err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	it, err := c.reads.GetItem(ctx, id)
	if err != nil {
		return nil, mcpToolFailure("mux__get_calendar_event", tb.ErrTemporarilyUnavailable, "calendars_are_unavailable", nil)
	}
	p, ok := eventPayload(it)
	if !ok {
		return nil, mcpToolFailure("mux__get_calendar_event", tb.ErrNotFound, "no_such_event", nil)
	}
	cv, err := c.reads.GetConversation(ctx, it.ConversationID)
	if err != nil || !s.calendarEvent(cv) || calendarRef(cv.AccountID, p.CalendarID) != in.CalendarRef {
		return nil, mcpToolFailure("mux__get_calendar_event", tb.ErrNotFound, "no_such_event", nil)
	}
	record := c.eventRecord(it, cv, p, call.Profile, c.newCalendarAccounts(ctx).name(cv, p.CalendarID), call.Grant.HasScope(tb.ScopePeople))
	return &tb.Result{Records: []tb.Record{c.muxAIItemLink(ctx, call, record, cv, it)}}, nil
}

// ---- reviewed event creation ----

// calendarWrite is one approved event write the host performs through its calendar adapter.
type calendarWrite struct {
	OperationID string `json:"operation_id"`
	ExpiresAt   int64  `json:"expires_at,omitempty"`
	Action      string `json:"action,omitempty"`
	ProfileID   string `json:"profile_id,omitempty"`
	CalendarID  string `json:"calendar_id"`
	AccountName string `json:"account_name"`
	AccountType string `json:"account_type"`
	Title       string `json:"title"`
	Start       int64  `json:"start"`
	End         int64  `json:"end"`
	Zone        string `json:"zone"`
	AllDay      bool   `json:"all_day"`
	Location    string `json:"location,omitempty"`
	Description string `json:"description,omitempty"`
}

// calendarWriteDone is the host's answer.
type calendarWriteDone struct {
	OperationID string `json:"operation_id"`
	OK          bool   `json:"ok"`
	EventID     string `json:"event_id,omitempty"`
	CalendarID  string `json:"calendar_id,omitempty"`
	AccountID   string `json:"account_id,omitempty"`
	Error       string `json:"error,omitempty"`
}

const mcpCalendarWriteWait = 20 * time.Second

type calendarWriteWaiter struct {
	done      chan calendarWriteDone
	ctx       context.Context
	expires   time.Time
	internal  bool
	action    string
	profile   string
	claimed   bool
	completed bool
}

// mcpCalendarWrite asks the host to write the event and waits for its answer; tests replace it.
func (c *Core) mcpCalendarWrite(ctx context.Context, source tb.Source, w calendarWrite) (calendarWriteDone, error) {
	waiter := &calendarWriteWaiter{done: make(chan calendarWriteDone, 1), ctx: ctx,
		expires: time.Now().Add(mcpCalendarWriteWait), internal: source == tb.SourceMuxAI,
		action: w.Action, profile: w.ProfileID}
	c.mcp.mu.Lock()
	f := c.mcp.calendarWrite
	if c.mcp.calendarWaits == nil {
		c.mcp.calendarWaits = map[string]*calendarWriteWaiter{}
	}
	if c.mcp.calendarWaits[w.OperationID] != nil {
		c.mcp.mu.Unlock()
		return calendarWriteDone{}, errors.New("calendar operation is already pending")
	}
	c.mcp.calendarWaits[w.OperationID] = waiter
	c.mcp.mu.Unlock()
	defer func() {
		c.mcp.mu.Lock()
		delete(c.mcp.calendarWaits, w.OperationID)
		c.mcp.mu.Unlock()
	}()
	if f != nil {
		return f(w)
	}
	kind := "mcp.calendar.write"
	if waiter.internal {
		kind = "muxai.calendar.write"
		w.ExpiresAt = waiter.expires.UnixMilli()
	}
	if err := ctx.Err(); waiter.internal && err != nil {
		return calendarWriteDone{Error: "cancelled"}, nil
	}
	timer := time.NewTimer(time.Until(waiter.expires))
	defer timer.Stop()
	c.publish(map[string]any{"type": kind, "data": w})
	select {
	case d := <-waiter.done:
		return d, nil
	case <-timer.C:
		return c.stoppedCalendarWrite(waiter, "expired", errors.New("no answer"))
	case <-ctx.Done():
		return c.stoppedCalendarWrite(waiter, "cancelled", ctx.Err())
	}
}

// stoppedCalendarWrite ends a wait that timed out or was cancelled. An answer the host already
// delivered is the result, and no later one is accepted.
func (c *Core) stoppedCalendarWrite(w *calendarWriteWaiter, state string, err error) (calendarWriteDone, error) {
	c.mcp.mu.Lock()
	defer c.mcp.mu.Unlock()
	if w.completed {
		return <-w.done, nil
	}
	w.completed = true
	if w.internal && !w.claimed {
		return calendarWriteDone{Error: state}, nil
	}
	return calendarWriteDone{}, err
}

func (w *calendarWriteWaiter) claimable() bool {
	return w != nil && w.internal && !w.claimed && !w.completed &&
		w.ctx.Err() == nil && time.Now().Before(w.expires)
}

// checkLocalCalendarAccessPrompt lets the trusted host prompt for OS access while the exact
// approved local calendar write is pending. It does not give the host permission to write.
func (c *Core) checkLocalCalendarAccessPrompt(operation, profile string) bool {
	if profile == "" || profile == store.EverythingProfile {
		return false
	}
	prefs, err := c.reads.Prefs(c.ctx, "")
	if err != nil {
		return false
	}
	active := prefs["profile.active"]
	if active == "" {
		active = store.GlobalProfile
	}
	if active != profile {
		return false
	}
	c.mcp.mu.Lock()
	defer c.mcp.mu.Unlock()
	w := c.mcp.calendarWaits[operation]
	return w.claimable() && w.action == "create_local_calendar" && w.profile == profile
}

// claimMuxAICalendarWrite admits the app's native write once, after its OS permission check.
func (c *Core) claimMuxAICalendarWrite(operation string) bool {
	c.mcp.mu.Lock()
	defer c.mcp.mu.Unlock()
	w := c.mcp.calendarWaits[operation]
	if !w.claimable() {
		return false
	}
	w.claimed = true
	return true
}

// mcpCalendarWriteDone delivers the host's answer to a waiting write.
func (c *Core) mcpCalendarWriteDone(d calendarWriteDone) bool {
	c.mcp.mu.Lock()
	defer c.mcp.mu.Unlock()
	w := c.mcp.calendarWaits[d.OperationID]
	if w == nil || w.completed || (w.internal && !w.claimed && (d.OK || d.Error == "unknown")) {
		return false
	}
	w.completed = true
	w.done <- d
	return true
}

type calendarCreateDetail struct {
	Action      string `json:"action"`
	CalendarRef string `json:"calendar_ref"`
	Calendar    string `json:"calendar"`
	AccountID   string `json:"account_id"`
	Title       string `json:"title"`
	Start       string `json:"start"`
	End         string `json:"end"`
	Timezone    string `json:"timezone"`
	AllDay      bool   `json:"all_day,omitempty"`
	Location    string `json:"location,omitempty"`
	Notes       string `json:"notes,omitempty"`
	write       calendarWrite
}

func (d *calendarCreateDetail) review() *tb.Review {
	detail, _ := json.Marshal(d)
	target, _ := json.Marshal([]string{d.AccountID, d.write.CalendarID, d.write.AccountType, d.write.AccountName})
	summary := mcpToolReview("mux__calendar_event_create", map[string]any{"title": d.Title, "calendar": d.Calendar})
	return &tb.Review{Summary: summary, Detail: detail, Binding: fmt.Sprintf("%x", sha256.Sum256(target))}
}

func (c *Core) registerMuxCalendarWriteTools(b *tb.Broker) {
	calendarEventCreatePrompt := prompts.MustTool("mux__calendar_event_create")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.calendar_create", Group: tb.GroupCalendar, Title: "Create a calendar event",
		Description:     calendarEventCreatePrompt.Description,
		Scopes:          []tb.Scope{tb.ScopeCalendar, tb.ScopeCalendarCreate},
		Approval:        tb.ApprovalAlways,
		Annotations:     tb.Annotations{OpenWorld: true},
		ExternalOnly:    !c.cfg.AndroidHost || c.cfg.MacHost,
		ShowWhenBlocked: true,
		Input:           calendarEventCreatePrompt.Input,
		Prepare: func(ctx context.Context, call *tb.Call) (*tb.Review, error) {
			d, err := c.resolveCalendarCreate(ctx, call)
			if err != nil {
				return nil, err
			}
			return d.review(), nil
		},
		Execute: func(ctx context.Context, call *tb.Call, reviewed *tb.Review) (*tb.Result, error) {
			if !call.Approved {
				return nil, mcpToolFailure("mux__calendar_event_create", tb.ErrApprovalRequired, "approval_required", nil)
			}
			d, err := c.resolveCalendarCreate(ctx, call)
			if err != nil {
				return nil, err
			}
			resolved := d.review()
			if reviewed == nil || reviewed.Binding != resolved.Binding || !bytes.Equal(reviewed.Detail, resolved.Detail) {
				return nil, mcpToolFailure("mux__calendar_event_create", tb.ErrStaleReview, "calendar_review_stale", nil)
			}
			d.write.OperationID = call.OperationID
			done, err := c.mcpCalendarWrite(ctx, call.Source, d.write)
			r := &tb.Result{}
			switch {
			case err != nil || done.Error == "unknown" || (done.OK && strings.TrimSpace(done.EventID) == ""):
				// The adapter may or may not have written it: never retry, report unknown.
				return r, mcpToolData(r, "mux__calendar_event_create", "unknown", nil)
			case done.Error == "permission_denied":
				return nil, mcpToolFailure("mux__calendar_event_create", tb.ErrPermissionMissing, "calendar_edit_permission_required", nil)
			case done.Error == "expired":
				return nil, mcpToolFailure("mux__calendar_event_create", tb.ErrStaleReview, "permission_expired", nil)
			case done.Error == "cancelled":
				return nil, mcpToolFailure("mux__calendar_event_create", tb.ErrCancelled, "event_cancelled", nil)
			case done.Error == "unsupported":
				return nil, mcpToolFailure("mux__calendar_event_create", tb.ErrUnsupported, "device_cannot_create_calendar_events", nil)
			case !done.OK || done.Error != "":
				return nil, mcpToolFailure("mux__calendar_event_create", tb.ErrUnsupported, "provider_rejected", nil)
			}
			if call.Source == tb.SourceMuxAI {
				r.CalendarEvent = &tb.CalendarEventReceipt{
					ProfileID: call.Profile, AccountID: d.AccountID, CalendarID: d.write.CalendarID,
					EventID: done.EventID, Calendar: d.Calendar, Title: d.Title, Start: d.write.Start,
					End: d.write.End, Zone: d.Timezone, AllDay: d.AllDay,
				}
			}
			return r, mcpToolData(r, "mux__calendar_event_create", "success", map[string]any{"provider_event_id": done.EventID})
		},
	})
}

// deviceCalendars reads the calendars the host last synced for one device network.
func (c *Core) deviceCalendars(ctx context.Context, network string) []devicecalendar.Calendar {
	var cals []devicecalendar.Calendar
	_, _ = c.reads.SourceStateJSON(ctx, network, "calendars", &cals)
	return cals
}

func (c *Core) scopedDeviceCalendars(call *tb.Call) ([]workspaceCalendar, string, error) {
	workspace, err := c.calendarWorkspace(call.Profile)
	if err != nil {
		return nil, "", mcpToolFailure("shared/calendar", tb.ErrTemporarilyUnavailable, "calendars_are_unavailable", nil)
	}
	network := devicecalendar.NetworkAndroid
	if c.cfg.MacHost {
		network = devicecalendar.NetworkMac
	}
	var calendars []workspaceCalendar
	for _, cal := range workspace.Calendars {
		if cal.Source == "" && call.AccountAllowed(network, cal.AccountID) {
			calendars = append(calendars, cal)
		}
	}
	return calendars, network, nil
}

func (c *Core) resolveCalendarCreate(ctx context.Context, call *tb.Call) (*calendarCreateDetail, error) {
	if call.Source == tb.SourceMuxAI {
		if err := c.checkCompareProfile(ctx, call.Profile); err != nil {
			return nil, mcpToolFailure("mux__calendar_event_create", tb.ErrStaleReview, "profile_changed", nil)
		}
	}
	var in struct {
		ProfileID   string `json:"profile_id"`
		CalendarRef string `json:"calendar_ref"`
		Title       string `json:"title"`
		Start       string `json:"start"`
		End         string `json:"end"`
		Timezone    string `json:"timezone"`
		AllDay      bool   `json:"all_day"`
		Location    string `json:"location"`
		Notes       string `json:"notes"`
		RequestID   string `json:"request_id"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" || len([]rune(title)) > 300 || len([]rune(in.Location)) > 500 || len([]rune(in.Notes)) > mcpBodyMax {
		return nil, mcpToolFailure("mux__calendar_event_create", tb.ErrInvalidArgument, "title_location_or_notes_are", nil)
	}
	start, err := parseRFC3339(in.Start, "start")
	if err != nil {
		return nil, err
	}
	end, err := parseRFC3339(in.End, "end")
	if err != nil {
		return nil, err
	}
	if !end.After(start) || end.Sub(start) > 14*24*time.Hour {
		return nil, mcpToolFailure("mux__calendar_event_create", tb.ErrInvalidArgument, "end_must_follow_start_within", nil)
	}
	if _, err := time.LoadLocation(in.Timezone); err != nil || in.Timezone == "" {
		return nil, mcpToolFailure("mux__calendar_event_create", tb.ErrInvalidArgument, "timezone_must_be_an_iana", nil)
	}
	accountID, calendarID, ok := strings.Cut(in.CalendarRef, "|")
	if !ok || accountID == "" || calendarID == "" {
		return nil, mcpToolFailure("mux__calendar_event_create", tb.ErrNotFound, "choose_an_existing_calendar_from", nil)
	}
	a, err := c.reads.GetAccount(ctx, accountID)
	if err != nil || a == nil || !call.AccountAllowed(a.Network, a.ID) {
		return nil, mcpToolFailure("mux__calendar_event_create", tb.ErrNotFound, "no_such_calendar", nil)
	}
	calendars, network, err := c.scopedDeviceCalendars(call)
	if err != nil {
		return nil, err
	}
	var cal *workspaceCalendar
	for _, k := range calendars {
		if k.ID == calendarID && network == a.Network && k.AccountID == accountID {
			cal = &k
			break
		}
	}
	if cal == nil {
		return nil, mcpToolFailure("mux__calendar_event_create", tb.ErrNotFound, "calendar_is_unavailable_in_the", nil)
	}
	if !cal.Writable {
		return nil, mcpToolFailure("mux__calendar_event_create", tb.ErrUnsupported, "read_only_calendar", nil)
	}
	if !cal.Shown {
		return nil, mcpToolFailure("mux__calendar_event_create", tb.ErrNotFound, "calendar_is_unavailable_in_the", nil)
	}
	ref := calendarRef(accountID, calendarID)
	d := &calendarCreateDetail{Action: "create_event", CalendarRef: ref, Calendar: cal.Name, AccountID: accountID, Title: title,
		Start: start.UTC().Format(time.RFC3339), End: end.UTC().Format(time.RFC3339), Timezone: in.Timezone, AllDay: in.AllDay,
		Location: strings.TrimSpace(in.Location), Notes: strings.TrimSpace(in.Notes)}
	d.write = calendarWrite{CalendarID: calendarID, AccountName: cal.AccountName, AccountType: cal.AccountType, Title: title,
		Start: start.UnixMilli(), End: end.UnixMilli(), Zone: in.Timezone, AllDay: in.AllDay, Location: d.Location, Description: d.Notes}
	return d, nil
}
