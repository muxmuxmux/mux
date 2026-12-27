//go:build !no_signal

package localmx

import (
	"math"
	"testing"
	"time"
)

// A story carries its sender's clock, which can run a little ahead of this device's.
func TestSignalStoryCurrentAllowsForTheSendersClock(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	at := func(d time.Duration) uint64 { return uint64(now.Add(d).UnixMilli()) }
	for name, tc := range map[string]struct {
		ts   uint64
		want bool
	}{
		"just sent":                 {at(0), true},
		"two seconds ahead":         {at(2 * time.Second), true},
		"beyond any clock skew":     {at(time.Hour), false},
		"almost a day old":          {at(-24*time.Hour + time.Millisecond), true},
		"a day old":                 {at(-24 * time.Hour), false},
		"no timestamp":              {0, false},
		"the largest representable": {math.MaxUint64, false},
	} {
		if got := signalStoryCurrent(tc.ts, now); got != tc.want {
			t.Errorf("%s: current = %v, want %v", name, got, tc.want)
		}
	}
}
