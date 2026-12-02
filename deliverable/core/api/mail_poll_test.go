package api

import (
	"testing"
	"time"

	"most/core/sources/gmail"
)

// A server without IMAP IDLE: every minute while the app is open or the screen is on, otherwise
// the wake policy's interval, never more than 5 minutes.
func TestMailPollInterval(t *testing.T) {
	c, _ := newBareCore(t)
	if got := c.mailPollInterval(); got != gmail.DefaultPollInterval {
		t.Fatalf("before any device report: %v", got)
	}
	call(t, c, "device.state", map[string]any{"screen_on": true, "network": "wifi", "reason": "screen_on"})
	if got := c.mailPollInterval(); got != time.Minute {
		t.Fatalf("screen on: %v", got)
	}
	// No chat connection needs a check here: the longest wait.
	call(t, c, "device.state", map[string]any{"screen_on": false, "power_save": true, "network": "wifi", "reason": "screen_off"})
	if got := c.mailPollInterval(); got != mailPollMax {
		t.Fatalf("screen off, Battery Saver: %v", got)
	}
	// Charging keeps the 60 s cadence.
	call(t, c, "device.state", map[string]any{"screen_on": false, "charging": true, "network": "wifi", "reason": "power"})
	if got := c.mailPollInterval(); got != time.Minute {
		t.Fatalf("screen off, charging: %v", got)
	}
	call(t, c, "app.visible", map[string]any{"visible": true})
	if got := c.mailPollInterval(); got != time.Minute {
		t.Fatalf("app open: %v", got)
	}
}
