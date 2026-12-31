package api

import (
	"maps"
	"sync"
	"time"

	"most/core/wakepolicy"
)

// Connection keepalive (chat-networks.md, "Telegram keepalive"; apps.md, "Background connection").
// Go's timers stop while the phone's CPU sleeps, so the networks' own keepalives stop too and the
// servers close idle sockets (Telegram after about 115 s). The core therefore asks to be woken
// through the shared timer and then sends one keepalive on connections due for a check. How
// often is the wake policy's decision: 60 s while the phone is in use, stretched up to the cap while
// it is not (battery.md).

type keepaliveState struct {
	mu            sync.Mutex
	last          time.Time
	lastByAccount map[string]time.Time
}

// hasKeepaliveTargets reports whether any running network with a keepalive has a login.
func (c *Core) hasKeepaliveTargets() bool {
	return len(c.keepaliveAccounts()) > 0
}

// keepaliveDue is the earliest eligible account deadline, or 0 when none needs a check.
func (c *Core) keepaliveDue() int64 {
	due, _, _ := c.keepalive.plan(c.now(), c.wakeDecision(), false)
	if due.IsZero() {
		return 0
	}
	return due.UnixMilli()
}

// markKeepalive records an explicit recovery check across the current connections.
func (c *Core) markKeepalive() {
	d, now := c.wakeDecision(), c.now()
	c.keepalive.mu.Lock()
	defer c.keepalive.mu.Unlock()
	c.keepalive.last = now
	c.keepalive.lastByAccount = make(map[string]time.Time, len(d.Accounts))
	for _, a := range d.Accounts {
		c.keepalive.lastByAccount[a.ID] = now
	}
}

// plan keeps account clocks in step with the current policy. Claiming and advancing due clocks
// under the same lock prevents the timer loop and platform handoff from dispatching twice.
func (s *keepaliveState) plan(now time.Time, d wakepolicy.Decision, claim bool) (time.Time, map[string]bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastByAccount == nil {
		s.lastByAccount = make(map[string]time.Time)
	}
	deadlines := make(map[string]time.Time, len(d.Accounts))
	var earliest time.Time
	for _, a := range d.Accounts {
		if a.IntervalSec <= 0 {
			continue
		}
		last, ok := s.lastByAccount[a.ID]
		if !ok || last.After(now) {
			last = now
			s.lastByAccount[a.ID] = last
		}
		due := last.Add(time.Duration(a.IntervalSec) * time.Second)
		deadlines[a.ID] = due
		if earliest.IsZero() || due.Before(earliest) {
			earliest = due
		}
	}
	maps.DeleteFunc(s.lastByAccount, func(id string, _ time.Time) bool { return deadlines[id].IsZero() })
	if !claim || earliest.IsZero() || earliest.Sub(now) > keepaliveSlack(d.Connection()) {
		return earliest, nil, false
	}
	due := make(map[string]bool)
	fastest := false
	for _, a := range d.Accounts {
		deadline, ok := deadlines[a.ID]
		// The existing alarm slack belongs to the earliest deadline. Other accounts
		// piggyback only once their own deadline has arrived.
		if ok && (deadline.Equal(earliest) || !deadline.After(now)) {
			due[a.ID] = true
			s.lastByAccount[a.ID] = now
			fastest = fastest || a.IntervalSec == d.ConnectionSec
		}
	}
	s.last = now
	return earliest, due, fastest
}

// keepaliveSlack is how early a pass may run the keepalive: 5 s at 60 s, and the last half of a
// stretched interval, so a wake-up for something else (or an inexact alarm) serves it too
// (battery.md "Alarms on Android").
func keepaliveSlack(every time.Duration) time.Duration {
	if every <= wakepolicy.MinInterval {
		return 5 * time.Second
	}
	return every / 2
}

// runKeepaliveIfDue dispatches the eligible accounts claimed for this timer pass.
func (c *Core) runKeepaliveIfDue(reason string) bool {
	_, due, fastest := c.keepalive.plan(c.now(), c.wakeDecision(), true)
	if len(due) == 0 {
		return false
	}
	if reason == "timer" {
		// Android may still be holding the alarm for the check just claimed. Replace
		// it before the connector work; the timer loop recalculates its own wait.
		c.publishPlatformWake()
	}
	c.checkConnections(reason, due, fastest)
	return true
}
