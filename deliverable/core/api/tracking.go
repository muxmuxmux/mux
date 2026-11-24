package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	srctracking "most/core/sources/tracking"
)

// Tracking (tracking.md): deliveries, flights and bookings from stored emails and texts. The
// engine reads new items shortly after they arrive, runs the backfill once, polls the user's
// optional services at poll passes and fires its reminders as exact schedules. Logs carry counts
// only, never numbers, codes, names or text.

type trackingState struct {
	scanning  atomic.Bool
	again     atomic.Bool
	polling   atomic.Bool
	kickTimer atomic.Pointer[time.Timer]
}

func (c *Core) startTracking() {
	c.tracking = srctracking.New(srctracking.Options{
		Store: c.Store, Sink: (*sink)(c), Secrets: c.secrets, HTTP: &http.Client{Timeout: 30 * time.Second},
		Loc: c.location,
		Blobs: func(ref string) ([]byte, error) {
			if c.blobs == nil || len(ref) < 3 || strings.ContainsAny(ref, `/\.`) {
				return nil, errors.New("no blob")
			}
			return os.ReadFile(filepath.Join(c.blobs.Dir, ref[:2], ref))
		},
	})
	if err := c.tracking.Start(c.ctx); err != nil {
		c.log.Warn().Err(err).Msg("Tracking failed to start")
		return
	}
	c.runTrackingScan()
}

// kickTracking reads new emails and texts a moment after they arrive, coalescing bursts.
func (c *Core) kickTracking() {
	if c.tracking == nil {
		return
	}
	t := time.AfterFunc(3*time.Second, c.runTrackingScan)
	if old := c.trk.kickTimer.Swap(t); old != nil {
		old.Stop()
	}
}

// runTrackingScan runs the backfill when it is due, else reads what arrived, one run at a time.
func (c *Core) runTrackingScan() {
	if c.tracking == nil || c.ctx.Err() != nil {
		return
	}
	if !c.trk.scanning.CompareAndSwap(false, true) {
		c.trk.again.Store(true)
		return
	}
	c.sourcesWG.Add(1)
	go func() {
		defer c.sourcesWG.Done()
		defer c.trk.scanning.Store(false)
		for {
			c.trk.again.Store(false)
			changed := false
			if c.tracking.BackfillDue(c.ctx) {
				c.publish(map[string]any{"type": "tracking.changed"})
				started := time.Now()
				res, err := c.tracking.Backfill(c.ctx)
				if err != nil {
					c.log.Warn().Err(err).Msg("Tracking backfill failed")
				} else {
					// Counts only (safety.md).
					c.log.Info().Int("emails", res.Emails).Int("texts", res.Texts).Int("parsed", res.Parsed).Int("created", res.Created).
						Int("deliveries", res.Deliveries).Int("flights", res.Flights).Int("others", res.Others).Int("skipped", res.Skipped).
						Dur("took", time.Since(started)).Msg("Tracking backfill done")
					changed = true
				}
			} else if ch, err := c.tracking.ScanNew(c.ctx); err != nil {
				c.log.Warn().Err(err).Msg("Tracking scan failed")
			} else {
				changed = ch
			}
			if changed {
				c.tracking.UpdateAccountMessage(c.ctx)
				c.trackingChanged()
			}
			if !c.trk.again.Load() || c.ctx.Err() != nil {
				return
			}
		}
	}()
}

func (c *Core) trackingChanged() {
	c.markPeopleDirty()
	c.publish(map[string]any{"type": "hub.changed"})
	c.publish(map[string]any{"type": "tracking.changed"})
	c.publishAccount(srctracking.AccountID)
	c.publishNextTimer()
}

// fireTracking fires due reminders and archives what is over; at every timer pass.
func (c *Core) fireTracking() {
	if c.tracking == nil {
		return
	}
	n := c.tracking.FireReminders(c.ctx)
	a := c.tracking.ArchivePass(c.ctx)
	if n > 0 || a > 0 {
		c.log.Info().Int("reminders", n).Int("archived", a).Msg("Tracking reminders and archive")
		c.trackingChanged()
	}
}

// pollTracking runs the due service polls off the timer's goroutine (a poll pass).
func (c *Core) pollTracking() {
	if c.tracking == nil || c.tracking.NextPollDue(c.ctx) == 0 || c.tracking.NextPollDue(c.ctx) > time.Now().UnixMilli() {
		return
	}
	if !c.trk.polling.CompareAndSwap(false, true) {
		return
	}
	c.sourcesWG.Add(1)
	go func() {
		defer c.sourcesWG.Done()
		defer c.trk.polling.Store(false)
		if c.tracking.PollDue(c.ctx) {
			c.trackingChanged()
		}
		c.publishNextTimer()
	}()
}

func (c *Core) nextTrackingPoll() int64 {
	if c.tracking == nil {
		return 0
	}
	return c.tracking.NextPollDue(c.ctx)
}

func (c *Core) nextTrackingReminder() int64 {
	if c.tracking == nil {
		return 0
	}
	return c.tracking.NextReminderDue(c.ctx)
}

// TrackingStatus is the tracking.status answer.
type TrackingStatus struct {
	srctracking.Settings
	srctracking.Active
	Backfill srctracking.BackfillResult  `json:"backfill"`
	Services []srctracking.ServiceStatus `json:"services"`
}

func (c *Core) trackingStatus() (*TrackingStatus, error) {
	if c.tracking == nil {
		return nil, errors.New("tracking is not running")
	}
	a, err := c.tracking.CountActive(c.ctx)
	if err != nil {
		return nil, err
	}
	return &TrackingStatus{Settings: c.tracking.Settings(c.ctx), Active: a, Backfill: c.tracking.LastBackfill(c.ctx),
		Services: c.tracking.ServiceStatuses(c.ctx)}, nil
}

func (c *Core) handleTracking(method string, params json.RawMessage) (result any, ok bool, err error) {
	if !strings.HasPrefix(method, "tracking.") {
		return nil, false, nil
	}
	ok = true
	if c.tracking == nil {
		return nil, ok, errors.New("tracking is not running")
	}
	switch method {
	case "tracking.status":
		st, err := c.trackingStatus()
		return st, ok, err
	case "tracking.set":
		p, err := parse[srctracking.Change](params)
		if err != nil {
			return nil, ok, err
		}
		if err = c.tracking.Set(c.ctx, p); err != nil {
			return nil, ok, err
		}
		if p.Enabled != nil && *p.Enabled {
			c.runTrackingScan()
		}
		c.trackingChanged()
		st, err := c.trackingStatus()
		return st, ok, err
	case "tracking.set_key":
		p, err := parse[struct {
			Service string `json:"service"`
			Key     string `json:"key"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		if err = c.tracking.SetKey(c.ctx, p.Service, p.Key); err != nil {
			return nil, ok, err
		}
		c.log.Info().Str("service", p.Service).Bool("set", p.Key != "").Msg("Tracking service key changed")
		c.trackingChanged()
		st, err := c.trackingStatus()
		return st, ok, err
	case "tracking.rescan":
		if err = c.tracking.Rescan(c.ctx); err != nil {
			return nil, ok, err
		}
		c.runTrackingScan()
		st, err := c.trackingStatus()
		return st, ok, err
	case "tracking.card":
		p, err := parse[struct {
			ConversationID int64 `json:"conversation_id"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		card, err := c.tracking.Card(c.ctx, p.ConversationID)
		return card, ok, err
	case "tracking.refresh":
		p, err := parse[struct {
			ConversationID int64 `json:"conversation_id"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		id := c.tracking.RowOfConversation(c.ctx, p.ConversationID)
		if id == 0 {
			return nil, ok, errors.New("not a tracking chat")
		}
		changed, perr := c.tracking.Poll(c.ctx, id)
		if changed {
			c.trackingChanged()
		}
		card, err := c.tracking.Card(c.ctx, p.ConversationID)
		if perr != nil && err == nil {
			err = perr
		}
		return card, ok, err
	}
	return nil, ok, errors.New("unknown method " + method)
}
