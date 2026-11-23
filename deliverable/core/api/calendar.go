package api

import (
	"encoding/json"
	"fmt"
	"strconv"
	"sync"
	"time"

	"most/core/sources/devicecalendar"
	"most/core/store"
)

// The phone calendar (calendar-meetings.md): the platform sends its calendar read, the UI asks for
// the Agenda and Upcoming, and the core's timer moves event threads in the hub as events start and
// fires event reminders when the user turned them on.

// reminderLead is how far ahead of an event its reminders are looked for (a week's alert).
const reminderLead = 7 * 24 * time.Hour

// agendaOverlap is how long before a window an event may start and still be in progress in it.
const agendaOverlap = 2 * 24 * time.Hour

// AgendaEntry is one event instance on the Agenda or Upcoming, with its thread and activity sources.
type AgendaEntry struct {
	*store.EventEntry
	Sources []store.ActivitySource `json:"sources"`
}

func (c *Core) handleCalendar(method string, params json.RawMessage) (result any, ok bool, err error) {
	ctx := c.ctx
	switch method {
	case "calendar.device_sync":
		req, err := parse[devicecalendar.Request](params)
		if err != nil {
			return nil, true, err
		}
		if req.Network == "" {
			req.Network = devicecalendar.NetworkAndroid
		}
		if req.Network != devicecalendar.NetworkAndroid && req.Network != devicecalendar.NetworkMac {
			return nil, true, fmt.Errorf("unknown device calendar network %q", req.Network)
		}
		if err = c.Store.SetSourceStateJSON(ctx, req.Network, "calendars", req.Calendars); err != nil {
			return nil, true, err
		}
		res, err := devicecalendar.Sync(ctx, c.Store, &req)
		if err != nil {
			return nil, true, err
		}
		c.log.Info().Str("network", req.Network).Int("calendars", res.Calendars).Int("events", res.Events).
			Int("added", res.Added).Int("changed", res.Changed).Int("removed", res.Removed).Msg("Synced device calendar")
		for _, id := range res.Accounts {
			c.publishAccount(id)
		}
		if res.Added > 0 || res.Changed > 0 || res.Removed > 0 {
			c.markPeopleDirty()
			c.publishHubChanged()
			c.publish(map[string]any{"type": "calendar.changed"})
		}
		c.calendarTimerChanged()
		return res, true, nil

	case "calendar.device_state":
		p, err := parse[struct {
			Network string `json:"network"`
			State   string `json:"state"` // "off" or "error"
			Message string `json:"message"`
		}](params)
		if err != nil {
			return nil, true, err
		}
		if p.Network == "" {
			p.Network = devicecalendar.NetworkAndroid
		}
		state, msg := devicecalendar.StateError, p.Message
		if p.State == "off" {
			state, msg = devicecalendar.StateAccessOff, "Calendar access off"
		}
		ids, err := devicecalendar.SetState(ctx, c.Store, p.Network, state, msg)
		for _, id := range ids {
			c.publishAccount(id)
		}
		return nil, true, err

	case "calendar.agenda":
		p, err := parse[struct {
			FromTS    int64  `json:"from_ts"`
			ToTS      int64  `json:"to_ts"`
			ProfileID string `json:"profile_id"`
			Limit     int    `json:"limit"`
		}](params)
		if err != nil {
			return nil, true, err
		}
		res, err := c.agenda(p.FromTS, p.ToTS, p.ProfileID, p.Limit)
		return res, true, err

	case "calendar.sources":
		p, err := parse[struct {
			ItemID int64 `json:"item_id"`
		}](params)
		if err != nil {
			return nil, true, err
		}
		res, err := c.Store.ActivitySources(ctx, p.ItemID)
		return res, true, err

	case "calendar.settings":
		res, err := c.calendarSettings()
		return res, true, err

	case "calendar.set_reminders":
		p, err := parse[struct {
			On bool `json:"on"`
		}](params)
		if err != nil {
			return nil, true, err
		}
		value := ""
		if p.On {
			value = "on"
			// Reminders start from now: nothing that came due before is fired.
			if err = c.Store.SetPref(ctx, devicecalendar.PrefScope, "reminded_until", strconv.FormatInt(time.Now().UnixMilli(), 10)); err != nil {
				return nil, true, err
			}
		}
		if err = c.Store.SetPref(ctx, devicecalendar.PrefScope, "reminders", value); err != nil {
			return nil, true, err
		}
		c.calendarTimerChanged()
		res, err := c.calendarSettings()
		return res, true, err

	case "calendar.set_calendar":
		// The platform syncs again after this, so the calendar's events come or go.
		p, err := parse[struct {
			ID string `json:"id"`
			On bool   `json:"on"`
		}](params)
		if err != nil {
			return nil, true, err
		}
		if p.ID == "" {
			return nil, true, fmt.Errorf("id is required")
		}
		value := "off"
		if p.On {
			value = "on"
		}
		if err = c.Store.SetPref(ctx, devicecalendar.PrefScope, "cal/"+p.ID, value); err != nil {
			return nil, true, err
		}
		res, err := c.calendarSettings()
		return res, true, err
	}
	return nil, false, nil
}

// CalendarChoice is one calendar on the Calendars… list.
type CalendarChoice struct {
	devicecalendar.Calendar
	On bool `json:"on"`
}

// CalendarSettings is the Upcoming screen's settings.
type CalendarSettings struct {
	Reminders bool             `json:"reminders"`
	Calendars []CalendarChoice `json:"calendars"`
}

func (c *Core) calendarSettings() (*CalendarSettings, error) {
	prefs, err := c.Store.Prefs(c.ctx, devicecalendar.PrefScope)
	if err != nil {
		return nil, err
	}
	out := &CalendarSettings{Reminders: prefs["reminders"] == "on", Calendars: []CalendarChoice{}}
	for _, network := range []string{devicecalendar.NetworkAndroid, devicecalendar.NetworkMac} {
		var cals []devicecalendar.Calendar
		if _, err = c.Store.SourceStateJSON(c.ctx, network, "calendars", &cals); err != nil {
			return nil, err
		}
		for _, cal := range cals {
			out.Calendars = append(out.Calendars, CalendarChoice{Calendar: cal, On: devicecalendar.Included(cal, prefs)})
		}
	}
	return out, nil
}

// agenda lists the event instances in progress at from or starting before to, in a profile.
func (c *Core) agenda(from, to int64, profileID string, limit int) ([]*AgendaEntry, error) {
	if from <= 0 {
		from = time.Now().UnixMilli()
	}
	if to <= from {
		to = from + int64(24*time.Hour/time.Millisecond)
	}
	entries, err := c.Store.EventsBetween(c.ctx, from-int64(agendaOverlap/time.Millisecond), to, 0)
	if err != nil {
		return nil, err
	}
	var convs map[int64]bool
	if profileID != "" && profileID != store.EverythingProfile {
		if convs, _, err = c.Store.ProfileScope(c.ctx, profileID); err != nil {
			return nil, err
		}
	}
	out := []*AgendaEntry{}
	for _, e := range entries {
		var p devicecalendar.Payload
		if json.Unmarshal(e.Item.Payload, &p) != nil {
			continue
		}
		end := p.End
		if end <= e.Item.TS {
			end = e.Item.TS + 1
		}
		if end <= from {
			continue
		}
		if convs != nil && !convs[e.Item.ConversationID] {
			continue
		}
		sources, err := c.Store.ActivitySources(c.ctx, e.Item.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, &AgendaEntry{EventEntry: e, Sources: sources})
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

// calendarTimerChanged re-arms the timer after events or the reminder setting changed.
func (c *Core) calendarTimerChanged() {
	select {
	case c.reminderWake <- struct{}{}:
	default:
	}
	c.publishNextTimer()
}

func (c *Core) calendarRemindersOn() (bool, int64) {
	prefs, err := c.Store.Prefs(c.ctx, devicecalendar.PrefScope)
	if err != nil || prefs["reminders"] != "on" {
		return false, 0
	}
	until, _ := strconv.ParseInt(prefs["reminded_until"], 10, 64)
	return true, until
}

// eventReminder is one alert of an event instance, with its due time.
type eventReminder struct {
	entry   *store.EventEntry
	payload devicecalendar.Payload
	minutes int
	due     int64
}

// eventReminders lists the alerts due after since of the events that start in [since, startTo).
func (c *Core) eventReminders(since, startTo int64) ([]eventReminder, error) {
	entries, err := c.Store.EventsBetween(c.ctx, since, startTo, 0)
	if err != nil {
		return nil, err
	}
	var out []eventReminder
	for _, e := range entries {
		var p devicecalendar.Payload
		if json.Unmarshal(e.Item.Payload, &p) != nil || p.Cancelled || p.SelfStatus == "declined" {
			continue
		}
		for _, m := range p.Reminders {
			if m < 0 {
				continue
			}
			due := e.Item.TS - int64(m)*60_000
			if due > since {
				out = append(out, eventReminder{entry: e, payload: p, minutes: m, due: due})
			}
		}
	}
	return out, nil
}

// nextCalendarDue is when the calendar next needs the core awake: the next event start (its thread
// moves in the hub) or the next event reminder. 0 means never.
func (c *Core) nextCalendarDue() int64 {
	now := time.Now().UnixMilli()
	next, err := c.Store.NextEventStart(c.ctx, now)
	if err != nil {
		return 0
	}
	if on, until := c.calendarRemindersOn(); on {
		if until <= 0 {
			until = now
		}
		if rs, err := c.eventReminders(until, now+int64(reminderLead/time.Millisecond)); err == nil {
			for _, r := range rs {
				if next == 0 || r.due < next {
					next = r.due
				}
			}
		}
	}
	return next
}

var calendarFireMu sync.Mutex

// fireCalendar moves event threads whose start has come and fires due event reminders
// (calendar-meetings.md "Event reminders"). A reminder missed while the phone was off fires once,
// while its event has not ended.
func (c *Core) fireCalendar() {
	// The timer loop and the platform's alarm may both call this; one at a time fires each once.
	calendarFireMu.Lock()
	defer calendarFireMu.Unlock()
	now := time.Now().UnixMilli()
	if n, err := c.Store.RefreshEventActivity(c.ctx, now); err != nil {
		if c.ctx.Err() == nil {
			c.log.Warn().Err(err).Msg("Failed to refresh event threads")
		}
	} else if n > 0 {
		c.publishHubChanged()
		c.publish(map[string]any{"type": "calendar.changed"})
	}
	on, until := c.calendarRemindersOn()
	if !on {
		return
	}
	if until <= 0 {
		until = now
	}
	rs, err := c.eventReminders(until, now+int64(reminderLead/time.Millisecond))
	if err != nil {
		return
	}
	for _, r := range rs {
		if r.due > now {
			continue
		}
		end := r.payload.End
		if end <= r.entry.Item.TS {
			end = r.entry.Item.TS + 1
		}
		if end <= now {
			continue
		}
		evt := map[string]any{"type": "event.reminder", "item_id": r.entry.Item.ID,
			"conversation_id": r.entry.Item.ConversationID, "title": r.payload.Title, "start_ts": r.entry.Item.TS,
			"end_ts": r.payload.End, "all_day": r.payload.AllDay, "location": r.payload.Location,
			"join_url": r.payload.JoinURL, "join_kind": r.payload.JoinKind, "minutes": r.minutes}
		if r.entry.ThreadPersonID != nil {
			evt["person_id"] = *r.entry.ThreadPersonID
		}
		c.log.Info().Int64("item_id", r.entry.Item.ID).Int("minutes", r.minutes).Msg("Event reminder fired")
		c.publish(evt)
	}
	if err = c.Store.SetPref(c.ctx, devicecalendar.PrefScope, "reminded_until", strconv.FormatInt(now, 10)); err != nil {
		c.log.Warn().Err(err).Msg("Failed to keep the event reminder mark")
	}
}
