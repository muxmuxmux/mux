package api

import (
	"sync"
	"time"
)

// Connection keepalive (chat-networks.md, "Telegram keepalive"; apps.md, "Background connection").
// Go's timers stop while the phone's CPU sleeps, so the networks' own keepalives stop too and the
// servers close idle sockets (Telegram after about 115 s). The core therefore asks to be woken about
// once a minute through the shared timer (on Android, the one exact alarm) and then sends one
// keepalive on every connection that can take one.

// keepaliveEvery is under Telegram's idle timeout of about 115 s with room for a late alarm.
const keepaliveEvery = 60 * time.Second

type keepaliveState struct {
	mu   sync.Mutex
	last time.Time
}

// hasKeepaliveTargets reports whether any running network with a keepalive has a login.
func (c *Core) hasKeepaliveTargets() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, h := range c.bridges {
		if !h.running || h.net == nil || h.net.Wake == nil {
			continue
		}
		for _, login := range h.br.GetAllCachedUserLogins() {
			// An IRC login closed while the app is not open needs no keepalive (irc.md).
			if h.net.KeepaliveWanted == nil || h.net.KeepaliveWanted(login) {
				return true
			}
		}
	}
	return false
}

// keepaliveDue is when the next keepalive is due, or 0 when nothing needs one.
func (c *Core) keepaliveDue() int64 {
	if !c.hasKeepaliveTargets() {
		return 0
	}
	c.keepalive.mu.Lock()
	defer c.keepalive.mu.Unlock()
	if c.keepalive.last.IsZero() {
		c.keepalive.last = time.Now()
	}
	return c.keepalive.last.Add(keepaliveEvery).UnixMilli()
}

// markKeepalive records that every connection was just checked (a wake check counts too).
func (c *Core) markKeepalive() {
	c.keepalive.mu.Lock()
	c.keepalive.last = time.Now()
	c.keepalive.mu.Unlock()
}

// runKeepaliveIfDue sends the keepalives when they are due. Early calls (an alarm right after the
// loop ran them) do nothing.
func (c *Core) runKeepaliveIfDue(reason string) {
	due := c.keepaliveDue()
	if due == 0 || time.Until(time.UnixMilli(due)) > 5*time.Second {
		return
	}
	c.markKeepalive()
	c.wakeConnections(reason)
}
