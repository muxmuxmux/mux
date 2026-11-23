package api

import (
	"errors"
	"strings"
	"sync"
	"time"

	"most/core/store"
)

// Send later on the device (outbound.md). The core keeps the queue and sends each message at its
// due time; the app wakes the core for it with an exact alarm, and every start sends what is due.

const (
	// lateAfter marks a message sent this long after its time as sent late.
	lateAfter = 2 * time.Minute
	// retryFor keeps retrying a message that could not be sent, for example while its network is
	// still connecting after a start.
	retryFor   = time.Hour
	retryDelay = time.Minute
	// keepDone is how long sent, failed and cancelled messages stay in the Scheduled list.
	keepDone = 7 * 24 * time.Hour
)

type scheduler struct {
	mu      sync.Mutex
	timer   *time.Timer
	retryAt time.Time
	running sync.Mutex
}

func (c *Core) scheduleAdd(convID int64, text, replyTo string, dueTS int64) (*store.ScheduledSend, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("empty message")
	}
	if dueTS <= 0 {
		return nil, errors.New("pick a time to send it")
	}
	conv, err := c.Store.GetConversation(c.ctx, convID)
	if err != nil {
		return nil, err
	} else if conv == nil {
		return nil, errors.New("no such conversation")
	}
	m, err := c.Store.AddScheduled(c.ctx, convID, text, replyTo, dueTS)
	if err != nil {
		return nil, err
	}
	c.log.Info().Int64("scheduled_id", m.ID).Int64("conversation_id", convID).Time("due", time.UnixMilli(dueTS)).Msg("Scheduled a message")
	c.scheduledChanged()
	return m, nil
}

func (c *Core) scheduleUpdate(id int64, text string, dueTS int64) (*store.ScheduledSend, error) {
	text = strings.TrimSpace(text)
	if text == "" || dueTS <= 0 {
		return nil, errors.New("a scheduled message needs text and a time")
	}
	if err := c.Store.UpdateScheduled(c.ctx, id, text, dueTS); err != nil {
		return nil, err
	}
	c.scheduledChanged()
	return c.Store.GetScheduled(c.ctx, id)
}

func (c *Core) scheduleCancel(id int64) error {
	if err := c.Store.CancelScheduled(c.ctx, id); err != nil {
		return err
	}
	c.scheduledChanged()
	return nil
}

// scheduleSendNow sends a pending or failed message now; failed ones are sent again only this way,
// on the user's tap.
func (c *Core) scheduleSendNow(id int64) (*store.ScheduledSend, error) {
	if err := c.Store.RescheduleScheduled(c.ctx, id, time.Now().UnixMilli()); err != nil {
		return nil, err
	}
	c.runScheduled("send_now")
	return c.Store.GetScheduled(c.ctx, id)
}

func (c *Core) scheduleList() ([]*store.ScheduledSend, error) {
	return c.Store.ListScheduled(c.ctx, time.Now().Add(-keepDone).UnixMilli())
}

// runScheduled sends everything due now. It returns how many went out.
func (c *Core) runScheduled(reason string) int {
	c.sched.running.Lock()
	defer c.sched.running.Unlock()
	due, err := c.Store.ClaimDueScheduled(c.ctx, time.Now().UnixMilli())
	if err != nil {
		c.log.Err(err).Msg("Failed to read due scheduled messages")
		return 0
	}
	sent, retry := 0, false
	for _, m := range due {
		it, err := c.sendText(m.ConversationID, m.Text, m.ReplyTo)
		late := time.Since(time.UnixMilli(m.DueTS))
		log := c.log.With().Int64("scheduled_id", m.ID).Str("reason", reason).Dur("late", late).Logger()
		if err != nil {
			status := "failed"
			if late < retryFor {
				status, retry = "pending", true
			}
			log.Warn().Err(err).Str("status", status).Msg("Scheduled message not sent")
			_ = c.Store.FinishScheduled(c.ctx, m.ID, status, err.Error(), nil)
			continue
		}
		status := "sent"
		if late > lateAfter {
			status = "sent_late"
		}
		var itemID *int64
		if it != nil {
			itemID = &it.ID
		}
		if err = c.Store.FinishScheduled(c.ctx, m.ID, status, "", itemID); err != nil {
			log.Err(err).Msg("Failed to record a sent scheduled message")
		}
		log.Info().Str("status", status).Msg("Sent a scheduled message")
		sent++
	}
	c.sched.mu.Lock()
	if retry {
		c.sched.retryAt = time.Now().Add(retryDelay)
	} else {
		c.sched.retryAt = time.Time{}
	}
	c.sched.mu.Unlock()
	if len(due) > 0 {
		c.scheduledChanged()
	}
	return sent
}

// nextScheduledDue is when the core next needs to run: the earliest due time, but not before a
// pending retry.
func (c *Core) nextScheduledDue() int64 {
	next, err := c.Store.NextScheduledDue(c.ctx)
	if err != nil || next == 0 {
		return 0
	}
	c.sched.mu.Lock()
	retryAt := c.sched.retryAt
	c.sched.mu.Unlock()
	if r := retryAt.UnixMilli(); !retryAt.IsZero() && next < r {
		next = r
	}
	return next
}

// scheduledChanged re-arms the in-process timer and tells the app the next due time, so it can set
// its alarm.
func (c *Core) scheduledChanged() {
	next := c.nextScheduledDue()
	c.sched.mu.Lock()
	if c.sched.timer != nil {
		c.sched.timer.Stop()
		c.sched.timer = nil
	}
	if next > 0 {
		c.sched.timer = time.AfterFunc(time.Until(time.UnixMilli(next)), func() { c.runScheduled("timer") })
	}
	c.sched.mu.Unlock()
	c.publish(map[string]any{"type": "scheduled.changed", "next_due_ts": next})
}

// startScheduled runs once the networks have started: it fails messages a crash left half sent and
// sends everything due.
func (c *Core) startScheduled() {
	if err := c.Store.FailStuckScheduled(c.ctx); err != nil {
		c.log.Err(err).Msg("Failed to check interrupted scheduled messages")
	}
	if n := c.runScheduled("start"); n > 0 {
		c.log.Info().Int("sent", n).Msg("Sent scheduled messages that were due")
	}
	c.scheduledChanged()
}
