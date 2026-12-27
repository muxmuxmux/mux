package directory

import (
	"context"
	"testing"
	"time"
)

// stateSpy records the account's saved state at the moment its first page is requested.
type stateSpy struct {
	fakeTarget
	sync   *Sync
	before *State
}

func (f *stateSpy) ListPage(ctx context.Context, cursor string, size int) (Page, error) {
	if f.before == nil {
		f.before, _ = LoadState(ctx, f.sync.Store, f.account, f.network)
	}
	return f.fakeTarget.ListPage(ctx, cursor, size)
}

// A pass whose first page was interrupted (the core stopped during the request) resumes at the
// next step instead of never being scheduled again (directory.md "Sync modes": a pass is resumable).
func TestPassInterruptedDuringItsFirstPageResumes(t *testing.T) {
	ctx := context.Background()
	st, clk := openStore(t), newClock()
	ft := &stateSpy{}
	ft.network, ft.account, ft.people, ft.list = "telegram", "telegram:fixtures", []string{"Alice", "Bob"}, true
	newSync := func() *Sync { return &Sync{Store: st, Targets: func() []Target { return []Target{ft} }, Now: clk.now} }
	ft.sync = newSync()
	ft.sync.RunDue(ctx)
	if ft.before == nil || !ft.before.PassOpen {
		t.Fatalf("no open pass was saved before the request: %+v", ft.before)
	}
	// What a stop during that request leaves behind: the state saved before it, and no identities.
	if _, err := st.DB.Exec(`DELETE FROM most_identity`); err != nil {
		t.Fatal(err)
	}
	if err := ft.before.Save(ctx, st, ft.account); err != nil {
		t.Fatal(err)
	}
	clk.add(time.Minute)
	s := newSync()
	if due := s.NextDue(ctx); due != clk.now().UnixMilli() {
		t.Fatalf("the interrupted pass is due now, got %d", due)
	}
	if ran := s.RunDue(ctx); ran != 1 || countSources(t, st, ft.account) != 2 {
		t.Fatalf("the pass did not resume: ran %d, %d contacts", ran, countSources(t, st, ft.account))
	}
	if state, _ := LoadState(ctx, st, ft.account, ft.network); state.PassOpen || state.LastFull == 0 {
		t.Fatalf("the resumed pass did not finish: %+v", state)
	}
}

// A page that could not be saved is retried after a pause, not at once and not never: each retry
// is another request to the network.
func TestPageThatCannotBeSavedIsRetriedAfterAPause(t *testing.T) {
	ctx := context.Background()
	st, clk := openStore(t), newClock()
	ft := &fakeTarget{network: "telegram", account: "telegram:fixtures", people: []string{"Alice", "Bob"}, list: true}
	s := &Sync{Store: st, Targets: func() []Target { return []Target{ft} }, Now: clk.now}
	if _, err := st.DB.Exec(`CREATE TRIGGER test_import_abort BEFORE INSERT ON most_identity_source
		BEGIN SELECT RAISE(ABORT, 'fixture import failed'); END`); err != nil {
		t.Fatal(err)
	}
	s.RunDue(ctx)
	state, _ := LoadState(ctx, st, ft.account, ft.network)
	if ft.calls != 1 || state.LastError == "" || !state.PassOpen {
		t.Fatalf("expected one failed page: %d calls, %+v", ft.calls, state)
	}
	if due := s.NextDue(ctx); due != clk.now().Add(10*time.Minute).UnixMilli() {
		t.Fatalf("the retry is due in 10 minutes, got %v", time.UnixMilli(due).Sub(clk.now()))
	}
	clk.add(9 * time.Minute)
	if s.RunDue(ctx); ft.calls != 1 {
		t.Fatalf("the page was requested again before the pause passed: %d calls", ft.calls)
	}
	if _, err := st.DB.Exec(`DROP TRIGGER test_import_abort`); err != nil {
		t.Fatal(err)
	}
	clk.add(time.Minute)
	s.RunDue(ctx)
	if state, _ = LoadState(ctx, st, ft.account, ft.network); ft.calls != 2 || state.LastFull == 0 || countSources(t, st, ft.account) != 2 {
		t.Fatalf("the retry did not finish the pass: %d calls, %+v", ft.calls, state)
	}
}
