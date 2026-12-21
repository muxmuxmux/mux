package api

import (
	"reflect"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"

	"most/core/localmx"
	"most/core/networks"
	"most/core/wakepolicy"
)

func TestPeriodicKeepaliveAccountCadence(t *testing.T) {
	start := time.Unix(10_000, 0)
	fast := wakepolicy.AccountDecision{Account: wakepolicy.Account{ID: "telegram:fixture"}, IntervalSec: 100}
	slow := wakepolicy.AccountDecision{Account: wakepolicy.Account{ID: "whatsapp:fixture", Muted: true}, IntervalSec: 600}
	decision := wakepolicy.Decision{ConnectionSec: 100, Accounts: []wakepolicy.AccountDecision{fast, slow}}
	var state keepaliveState
	check := func(elapsed, deadline int, wantGmail bool, ids ...string) {
		t.Helper()
		got, accounts, gmail := state.plan(start.Add(time.Duration(elapsed)*time.Second), decision, true)
		want := map[string]bool(nil)
		if len(ids) != 0 {
			want = make(map[string]bool)
			for _, id := range ids {
				want[id] = true
			}
		}
		if !got.Equal(start.Add(time.Duration(deadline)*time.Second)) || !reflect.DeepEqual(accounts, want) || gmail != wantGmail {
			t.Fatalf("at %ds: deadline %s, accounts %v, Gmail %v; want %ds, %v, %v",
				elapsed, got.Sub(start), accounts, gmail, deadline, want, wantGmail)
		}
	}
	check(0, 100, false)
	check(49, 100, false)
	for _, sec := range []int{100, 200, 300, 400, 500} {
		check(sec, sec, true, fast.ID)
		check(sec, sec+100, false)
	}
	check(600, 600, true, fast.ID, slow.ID)
	check(600, 700, false)
}

func TestPeriodicKeepaliveIndependentDeadlinesAndRemoval(t *testing.T) {
	start := time.Unix(10_000, 0)
	fast := wakepolicy.AccountDecision{Account: wakepolicy.Account{ID: "fast"}, IntervalSec: 100}
	slow := wakepolicy.AccountDecision{Account: wakepolicy.Account{ID: "slow"}, IntervalSec: 150}
	decision := wakepolicy.Decision{ConnectionSec: 100, Accounts: []wakepolicy.AccountDecision{fast, slow}}
	var state keepaliveState
	state.plan(start, decision, false)
	_, due, gmail := state.plan(start.Add(100*time.Second), decision, true)
	if !due[fast.ID] || due[slow.ID] || !gmail {
		t.Fatalf("early pass: %v, Gmail %v", due, gmail)
	}
	atSlow := start.Add(150 * time.Second)
	next, due, gmail := state.plan(atSlow, decision, true)
	if !next.Equal(atSlow) || due[fast.ID] || !due[slow.ID] || gmail {
		t.Fatalf("slow account pass: %s, %v, Gmail %v", next, due, gmail)
	}
	// A removed or temporarily ineligible account disappears from the schedule.
	decision.Accounts = []wakepolicy.AccountDecision{slow}
	decision.ConnectionSec = 150
	state.plan(atSlow, decision, false)
	if _, ok := state.lastByAccount[fast.ID]; ok {
		t.Fatal("removed account kept its previous clock")
	}
	decision.Accounts = nil
	decision.ConnectionSec = 0
	if next, due, _ := state.plan(atSlow, decision, true); !next.IsZero() || len(due) != 0 || len(state.lastByAccount) != 0 {
		t.Fatalf("empty policy still scheduled a check: %s %v", next, due)
	}
	decision.Accounts = []wakepolicy.AccountDecision{fast}
	decision.ConnectionSec = 100
	if next, due, _ := state.plan(atSlow, decision, true); !next.Equal(atSlow.Add(100*time.Second)) || len(due) != 0 {
		t.Fatalf("re-enabled account did not wait its first interval: %s %v", next, due)
	}
}

func TestPeriodicKeepaliveRechecksConnectorEligibility(t *testing.T) {
	login := &bridgev2.UserLogin{UserLogin: &database.UserLogin{ID: "fixture"}}
	wanted := false
	n := &networks.Network{KeepaliveWanted: func(*bridgev2.UserLogin) bool { return wanted }}
	due := map[string]bool{localmx.AccountID("irc", login.ID): true}
	if connectionCheckSelected(due, "irc", n, login) {
		t.Fatal("periodic check selected an ineligible connector from a stale plan")
	}
	if !connectionCheckSelected(nil, "irc", n, login) {
		t.Fatal("explicit device recovery was filtered by periodic eligibility")
	}
	wanted = true
	if !connectionCheckSelected(due, "irc", n, login) || connectionCheckSelected(due, "signal", n, login) {
		t.Fatal("periodic check did not select exactly the eligible, due account")
	}
}

func TestPeriodicKeepalivePolicyChangeUsesElapsedTime(t *testing.T) {
	start := time.Unix(10_000, 0)
	a := wakepolicy.AccountDecision{Account: wakepolicy.Account{ID: "fixture"}, IntervalSec: 600}
	decision := wakepolicy.Decision{ConnectionSec: 600, Accounts: []wakepolicy.AccountDecision{a}}
	var state keepaliveState
	state.plan(start, decision, false)
	decision.ConnectionSec, decision.Accounts[0].IntervalSec = 100, 100
	now := start.Add(250 * time.Second)
	if _, due, _ := state.plan(now, decision, true); !due[a.ID] {
		t.Fatal("shorter interval did not count time already elapsed")
	}
	if next, due, _ := state.plan(now, decision, true); !next.Equal(now.Add(100*time.Second)) || len(due) != 0 {
		t.Fatalf("late wake replayed a missed check: %s %v", next, due)
	}
	var restarted keepaliveState
	if next, due, _ := restarted.plan(now, decision, true); !next.Equal(now.Add(100*time.Second)) || len(due) != 0 {
		t.Fatalf("fresh core did not start a new interval: %s %v", next, due)
	}
}
