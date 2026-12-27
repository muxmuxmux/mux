package kdeconnect

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testPingPin(id int) string { return fmt.Sprintf("%064x", id) }

func assertPingWait(t *testing.T, err error, wait time.Duration) {
	t.Helper()
	var rate *PingRateError
	if !errors.As(err, &rate) || rate.RetryAfter != wait {
		t.Fatalf("expected retry after %s, got %v", wait, err)
	}
}

func TestPingLimiterRollingWindowAndConcurrentAdmission(t *testing.T) {
	now := time.Unix(1700000000, 0)
	limiter := NewPingLimiter(func() time.Time { return now }, nil, nil)
	raceAttempts := func(attempts int, key func(int) int) int64 {
		t.Helper()
		var count atomic.Int64
		var wg sync.WaitGroup
		for i := range attempts {
			wg.Go(func() {
				if err := limiter.admit(testPingPin(key(i))); err == nil {
					count.Add(1)
				} else {
					var limited *PingRateError
					if !errors.As(err, &limited) {
						t.Errorf("admission failed for another reason: %v", err)
					}
				}
			})
		}
		wg.Wait()
		return count.Load()
	}
	if got := raceAttempts(32, func(int) int { return 1 }); got != 1 {
		t.Fatalf("concurrent attempts to one pin admitted %d", got)
	}
	assertPingWait(t, limiter.admit(testPingPin(1)), pingDeviceInterval)
	now = now.Add(3 * time.Second)
	if got := raceAttempts(32, func(i int) int { return i + 2 }); got != pingWindowLimit-1 {
		t.Fatalf("concurrent attempts to other pins admitted %d", got)
	}
	assertPingWait(t, limiter.admit(testPingPin(1)), 57*time.Second)
	now = now.Add(57 * time.Second)
	if err := limiter.admit(testPingPin(1)); err != nil {
		t.Fatal(err)
	}
	assertPingWait(t, limiter.admit(testPingPin(50)), 3*time.Second)
	if len(limiter.attempts) != pingWindowLimit {
		t.Fatalf("window grew to %d attempts", len(limiter.attempts))
	}
}

func TestPingLimiterRestoresDurableWindowAndBoundsClockRollback(t *testing.T) {
	now := time.Unix(1700000000, 0)
	var data string
	var writes int
	newLimiter := func() *PingLimiter {
		return NewPingLimiter(func() time.Time { return now },
			func() (string, error) { return data, nil },
			func(value string) error { writes++; data = value; return nil })
	}
	a := newLimiter()
	for i := range pingWindowLimit {
		if err := a.admit(testPingPin(i)); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(5 * time.Second)
	assertPingWait(t, newLimiter().admit(testPingPin(100)), 55*time.Second)

	now = now.Add(-12 * time.Hour)
	b := newLimiter()
	assertPingWait(t, b.admit(testPingPin(100)), time.Minute)
	now = now.Add(time.Minute - time.Second)
	assertPingWait(t, b.admit(testPingPin(100)), time.Second)
	if writes != pingWindowLimit {
		t.Fatalf("rejected attempts wrote the durable window %d times", writes-pingWindowLimit)
	}
	now = now.Add(time.Second)
	if err := b.admit(testPingPin(100)); err != nil {
		t.Fatal(err)
	}
	var saved []savedPingAttempt
	if err := json.Unmarshal([]byte(data), &saved); err != nil || len(saved) != 1 || saved[0].AtMillis != now.UnixMilli() {
		t.Fatalf("window was not replaced with the newly admitted attempt: %s, %v", data, err)
	}
}

func TestPingLimiterFailsClosedWithoutConsumingAnAttempt(t *testing.T) {
	now := time.Unix(1700000000, 0)
	failLoad, failSave := true, true
	fixtureError := errors.New("fixture unavailable")
	p := NewPingLimiter(func() time.Time { return now },
		func() (string, error) {
			if failLoad {
				return "", fixtureError
			}
			return "", nil
		},
		func(string) error {
			if failSave {
				return fixtureError
			}
			return nil
		})
	if err := p.admit(testPingPin(1)); !errors.Is(err, ErrPingLimitUnavailable) {
		t.Fatalf("admitted without restoring the window: %v", err)
	}
	failLoad = false
	if err := p.admit(testPingPin(1)); !errors.Is(err, ErrPingLimitUnavailable) {
		t.Fatalf("admitted without saving the window: %v", err)
	}
	failSave = false
	if err := p.admit(testPingPin(1)); err != nil {
		t.Fatalf("storage failure incorrectly consumed the window: %v", err)
	}
	assertPingWait(t, p.admit(testPingPin(1)), pingDeviceInterval)
}
