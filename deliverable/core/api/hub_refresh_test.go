package api

import (
	"encoding/json"
	"testing"
	"time"
)

// Pull-to-refresh checks the connections, opens the poll window and reloads the hub, and returns
// once the check is done (views.md "Hub buttons").
func TestHubRefresh(t *testing.T) {
	c, events := newBareCore(t)
	started := time.Now()
	var res struct {
		Checked *int `json:"checked"`
		Reset   *int `json:"reset"`
	}
	if err := json.Unmarshal(call(t, c, "hub.refresh", nil), &res); err != nil || res.Checked == nil || res.Reset == nil {
		t.Fatalf("hub.refresh: %+v, %v", res, err)
	}
	if took := time.Since(started); took > wakeTimeout+time.Second {
		t.Errorf("the refresh ends within the wake timeout: took %s", took)
	}
	if countType(events(), "hub.changed") == 0 {
		t.Error("the hub reloads after a refresh")
	}
	c.battery.mu.Lock()
	open := c.battery.wakeUntil.After(started)
	c.battery.mu.Unlock()
	if !open {
		t.Error("a refresh lets held polls run")
	}
}
