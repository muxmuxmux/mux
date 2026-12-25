package directory

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// Changes that other writers make to the account's state while a page is being saved are kept.
func TestStateChangedWhileAPageIsSavedIsKept(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		change func(*testing.T, *Live, *fakeTarget)
		check  func(*testing.T, *State, time.Time)
	}{
		"mode": {
			func(t *testing.T, l *Live, ft *fakeTarget) {
				if _, err := SetMode(ctx, l.Store, ft, ModeOff); err != nil {
					t.Error(err)
				}
			},
			func(t *testing.T, st *State, _ time.Time) {
				if st.Mode != ModeOff || st.PassOpen || st.FinishPending || st.LastFull != 0 {
					t.Fatalf("Off was overwritten by the running step: %+v", st)
				}
			},
		},
		"search budget": {
			func(t *testing.T, l *Live, ft *fakeTarget) {
				if _, err := l.claimRequest(ctx, ft, l.now(), false, false); err != nil {
					t.Error(err)
				}
			},
			func(t *testing.T, st *State, now time.Time) {
				if st.UsedToday(now, "search") != 1 || st.UsedToday(now, "directory") != 1 || st.LastFull == 0 {
					t.Fatalf("the search made meanwhile is not counted: %+v", st)
				}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			st, clk := openStore(t), newClock()
			ft := &fakeTarget{network: "telegram", account: "telegram:fixtures", people: []string{"Alice", "Bob"}, list: true, search: true}
			l := &Live{Store: st, Now: clk.now}
			changed := false
			st.Hooks.IdentityChanged = func(int64) {
				if !changed {
					changed = true
					tc.change(t, l, ft)
				}
			}
			(&Sync{Store: st, Targets: func() []Target { return []Target{ft} }, Now: clk.now}).RunDue(ctx)
			state, err := LoadState(ctx, st, ft.account, ft.network)
			if err != nil || !changed || countSources(t, st, ft.account) != 2 {
				t.Fatalf("the page was not saved: changed %v, %v", changed, err)
			}
			tc.check(t, state, clk.now())
		})
	}
}

// A request that worked does not end a wait the network asked for while it was in flight.
func TestSuccessKeepsAWaitAskedForMeanwhile(t *testing.T) {
	ctx := context.Background()
	l := &Live{Store: openStore(t), Now: newClock().now}
	ft := &fakeTarget{network: "telegram", account: "telegram:fixtures", search: true}
	if err := l.RunCandidateSearch(ctx, ft, func(ctx context.Context) error {
		if err := l.RunLookup(ctx, ft, func(context.Context) error { return &RateLimitError{Wait: time.Hour} }); err == nil {
			t.Error("the lookup did not report its rate limit")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	st, err := LoadState(ctx, l.Store, ft.account, ft.network)
	if err != nil || !st.BackingOff(l.now()) || st.BackoffS != 3600 {
		t.Fatalf("the wait was dropped: %+v, %v", st, err)
	}
}

// Daily budgets start over at the device's midnight, whatever zone the process runs in: inside an
// Android app time.Local is UTC.
func TestDailyBudgetsFollowTheDeviceTimeZone(t *testing.T) {
	ctx := context.Background()
	zone := time.FixedZone("fixture", -5*3600)
	st := openStore(t)
	// 22:00 on the device is already the next day in UTC.
	clk := &clock{t: time.Date(2026, 11, 23, 22, 0, 0, 0, zone).UTC()}
	location := func() *time.Location { return zone }
	rf := &rosterFake{fakeTarget: fakeTarget{network: "telegram", account: "telegram:fixtures", people: []string{"Alice"}, search: true}, pages: 9}
	s := &Sync{Store: st, Targets: func() []Target { return []Target{rf} }, Now: clk.now, Location: location}
	l := &Live{Store: st, Now: clk.now, Location: location}
	if _, err := l.claimRequest(ctx, rf, l.now(), false, false); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		s.RunDue(ctx)
		clk.add(11 * time.Minute)
	}
	if len(rf.steps) != 3 {
		t.Fatalf("steps before midnight: %d", len(rf.steps))
	}
	midnight := time.Date(2026, 11, 24, 0, 5, 0, 0, zone)
	if due := s.NextDue(ctx); due != midnight.UnixMilli() {
		t.Fatalf("a spent budget is whole again at %v, want %v", time.UnixMilli(due).In(zone), midnight)
	}
	state, _ := LoadState(ctx, st, rf.account, rf.network)
	if state.Day != "2026-11-23" || StatusOf(rf, state, s.now()).Searches != 1 {
		t.Fatalf("the day's searches are gone before the device's midnight: %+v", state)
	}
	clk.t = midnight.UTC()
	if s.RunDue(ctx); len(rf.steps) != 4 {
		t.Fatalf("the new day's budget was not used: %d steps", len(rf.steps))
	}
}

// searchTarget answers a search with search.
type searchTarget struct {
	*fakeTarget
	search func(context.Context) ([]Entry, error)
}

func (t searchTarget) Search(ctx context.Context, _ string) ([]Entry, error) { return t.search(ctx) }

// A search the user typed past still counts when the network answered it with a rate limit; one that
// only ended because it was cancelled says nothing about the account.
func TestCancelledSearchKeepsTheNetworksRateLimit(t *testing.T) {
	for name, tc := range map[string]struct {
		err     error
		waiting bool
	}{
		"rate limit": {&RateLimitError{Wait: time.Hour}, true},
		"cancelled":  {fmt.Errorf("GET /search?q=429: %w", context.Canceled), false},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			l := &Live{Store: openStore(t), Now: newClock().now}
			ft := &fakeTarget{network: "telegram", account: "telegram:fixtures", search: true}
			answer := func(context.Context) ([]Entry, error) { cancel(); return nil, tc.err }
			if r := l.RunNow(ctx, "typed", searchTarget{ft, answer}, "Alice", nil); r.State != "cancelled" {
				t.Fatalf("result: %+v", r)
			}
			st, err := LoadState(context.Background(), l.Store, ft.account, ft.network)
			if err != nil || st.BackingOff(l.now()) != tc.waiting || (st.LastError != "") != tc.waiting {
				t.Fatalf("waiting %v, want %v: %+v, %v", st.BackingOff(l.now()), tc.waiting, st, err)
			}
		})
	}
}

// Hidden people stay out of search even when the hidden list cannot be read (people.md "Hide").
func TestSearchShowsNobodyWhenTheHiddenListCannotBeRead(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	l := &Live{Store: st, Now: newClock().now}
	ft := &fakeTarget{network: "telegram", account: "telegram:fixtures", search: true, people: []string{"Alice Reed"}}
	if r := l.RunNow(ctx, "first", ft, "Alice", nil); r.State != "done" || len(r.Hits) != 1 {
		t.Fatalf("first search: %+v", r)
	}
	if _, err := st.DB.Exec(`DROP TABLE most_person_mark`); err != nil {
		t.Fatal(err)
	}
	if r := l.RunNow(ctx, "cached", ft, "Alice", nil); r.State != "error" || r.Error == "" || r.Hits == nil || len(r.Hits) != 0 {
		t.Fatalf("a search that cannot tell who is hidden: %+v", r)
	}
}
