package kdeconnect

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

const (
	pingDeviceInterval = 10 * time.Second
	pingWindow         = time.Minute
	pingWindowLimit    = 6
)

var ErrPingLimitUnavailable = errors.New("Ping is temporarily unavailable.")

// PingRateError is a definite refusal before any bytes were sent.
type PingRateError struct {
	RetryAfter time.Duration
}

func (e *PingRateError) Error() string {
	seconds := (e.RetryAfter + time.Second - 1) / time.Second
	if seconds == 1 {
		return "Wait 1 second before sending another Ping."
	}
	return fmt.Sprintf("Wait %d seconds before sending another Ping.", seconds)
}

type pingAttempt struct {
	fingerprint string
	at          time.Time
}

type savedPingAttempt struct {
	Fingerprint string `json:"fingerprint"`
	AtMillis    int64  `json:"at_ms"`
}

// PingLimiter admits a short window of attempts before dispatch. Core owns one limiter per
// installation, so changing connections or restarting the KDE node preserves the window.
type PingLimiter struct {
	mu       sync.Mutex
	now      func() time.Time
	load     func() (string, error)
	save     func(string) error
	loaded   bool
	attempts []pingAttempt
}

// NewPingLimiter can retain the window through a process restart using a single local store value.
// A standalone node uses an in-memory window.
func NewPingLimiter(now func() time.Time, load func() (string, error), save func(string) error) *PingLimiter {
	if now == nil {
		now = time.Now
	}
	return &PingLimiter{now: now, load: load, save: save}
}

func (p *PingLimiter) admit(fingerprint string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	if !p.loaded {
		if err := p.restore(now); err != nil {
			return err
		}
		p.loaded = true
	}
	cutoff := now.Add(-pingWindow)
	for len(p.attempts) != 0 && !p.attempts[0].at.After(cutoff) {
		p.attempts = p.attempts[1:]
	}

	var wait time.Duration
	for _, attempt := range p.attempts {
		if attempt.fingerprint == fingerprint {
			wait = max(wait, attempt.at.Add(pingDeviceInterval).Sub(now))
		}
	}
	if len(p.attempts) >= pingWindowLimit {
		wait = max(wait, p.attempts[0].at.Add(pingWindow).Sub(now))
	}
	if wait > 0 {
		return &PingRateError{RetryAfter: wait}
	}

	next := append(p.attempts, pingAttempt{fingerprint: fingerprint, at: now})
	if p.save != nil {
		saved := make([]savedPingAttempt, 0, len(next))
		for _, attempt := range next {
			saved = append(saved, savedPingAttempt{
				Fingerprint: attempt.fingerprint, AtMillis: now.UnixMilli() - now.Sub(attempt.at).Milliseconds(),
			})
		}
		raw, err := json.Marshal(saved)
		if err != nil || p.save(string(raw)) != nil {
			return ErrPingLimitUnavailable
		}
	}
	p.attempts = next
	return nil
}

func (p *PingLimiter) restore(now time.Time) error {
	if p.load == nil {
		return nil
	}
	raw, err := p.load()
	if err != nil || len(raw) > 1024 {
		return ErrPingLimitUnavailable
	}
	if raw == "" {
		return nil
	}
	var saved []savedPingAttempt
	if err = json.Unmarshal([]byte(raw), &saved); err != nil || len(saved) > pingWindowLimit {
		return ErrPingLimitUnavailable
	}
	// Rebase the window onto this process's clock. After a backward wall clock change, wait at
	// most a fresh minute while the process's monotonic clock advances.
	baseline := now.UnixMilli()
	if len(saved) != 0 {
		baseline = max(baseline, saved[len(saved)-1].AtMillis)
	}
	var previous int64
	var restored []pingAttempt
	for _, attempt := range saved {
		pin, err := hex.DecodeString(attempt.Fingerprint)
		if err != nil || len(pin) != 32 || attempt.AtMillis <= 0 || attempt.AtMillis < previous {
			return ErrPingLimitUnavailable
		}
		previous = attempt.AtMillis
		age := baseline - attempt.AtMillis
		if age < pingWindow.Milliseconds() {
			restored = append(restored, pingAttempt{fingerprint: attempt.Fingerprint, at: now.Add(-time.Duration(age) * time.Millisecond)})
		}
	}
	p.attempts = restored
	return nil
}
