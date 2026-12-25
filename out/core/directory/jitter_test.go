package directory

import (
	"fmt"
	"testing"
	"time"
)

// Accounts spread over the whole window (directory.md "Sync modes"): each keeps its own offset
// within ±Jitter, and the offsets do not bunch together.
func TestJitterSpreadsAccountsAcrossTheWindow(t *testing.T) {
	lo, hi := Jitter, -Jitter
	for i := range 200 {
		account := fmt.Sprint("telegram:", 1000+i)
		j := jitter(account)
		if j < -Jitter || j >= Jitter {
			t.Fatalf("jitter of %s is %v, outside ±%v", account, j, Jitter)
		}
		if j != jitter(account) {
			t.Fatalf("jitter of %s is not stable", account)
		}
		lo, hi = min(lo, j), max(hi, j)
	}
	if hi-lo < Jitter {
		t.Fatalf("200 accounts fall within %v of each other (%v to %v)", hi-lo, lo, hi)
	}
}

// A roster job keeps its pace (directory.md "Rosters"): an account's spread is up to 6 hours, and at
// most a quarter of a short interval, so a finished run is never due again at once.
func TestRosterSpreadStaysWithinAQuarterOfTheInterval(t *testing.T) {
	now := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	for _, every := range []time.Duration{time.Hour, 6 * time.Hour, 24 * time.Hour, Weekly} {
		limit := min(6*time.Hour, every/4)
		var lo, hi time.Duration
		for i := range 200 {
			account := fmt.Sprint("whatsapp:", 1000+i)
			spread := rosterSpread(account, every)
			if spread < -limit || spread > limit {
				t.Fatalf("a run every %v is spread by %v, more than %v", every, spread, limit)
			}
			if every >= 24*time.Hour && spread != jitter(account)/2 {
				t.Fatalf("a run every %v is spread by %v, want %v", every, spread, jitter(account)/2)
			}
			lo, hi = min(lo, spread), max(hi, spread)
			st := &State{Mode: ModeWeekly, Rosters: map[string]*RosterState{"groups": {LastDone: now.UnixMilli()}}}
			job := RosterJob{Name: "groups", Every: every, DayBudget: 3}
			if due := rosterDue(&fakeTarget{account: account}, st, job, now); due != now.Add(every+spread).UnixMilli() {
				t.Fatalf("a run finished now is due in %v, want %v", time.UnixMilli(due).Sub(now), every+spread)
			}
		}
		if hi-lo < limit {
			t.Fatalf("200 accounts fall within %v of each other for a run every %v", hi-lo, every)
		}
	}
}
