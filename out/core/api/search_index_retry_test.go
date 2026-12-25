package api

import (
	"testing"
	"time"
)

// A search index repair that keeps failing is tried less and less often (battery.md): the first
// retry comes as soon as before, and the wait then doubles up to half an hour.
func TestSearchIndexRetryDelayBacksOff(t *testing.T) {
	want := []time.Duration{30 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute,
		16 * time.Minute, 30 * time.Minute, 30 * time.Minute}
	for failures, d := range want {
		if got := searchIndexRetryDelay(failures); got != d {
			t.Errorf("after %d failures: %v, want %v", failures, got, d)
		}
	}
	if got := searchIndexRetryDelay(1 << 30); got != 30*time.Minute {
		t.Errorf("after very many failures: %v", got)
	}
}
