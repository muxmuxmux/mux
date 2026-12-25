package api

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"go.mau.fi/util/dbutil"
	_ "go.mau.fi/util/dbutil/litestream"

	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/localmx"
	"most/core/networks"
	"most/core/store"
)

func TestExtractPINZeroesEveryBuffer(t *testing.T) {
	raw := json.RawMessage(`"123456"`)
	pin, err := extractPIN(raw)
	if err != nil || string(pin) != "123456" {
		t.Fatalf("pin = %q, %v", pin, err)
	}
	for _, b := range raw {
		if b != 0 {
			t.Fatal("the request bytes still hold the PIN")
		}
	}
	for _, bad := range []string{`"12345"`, `"1234567"`, `"12a456"`, `123456`, `null`, ``} {
		raw := json.RawMessage(bad)
		if _, err := extractPIN(raw); !errors.Is(err, networks.ErrHistoryPINFormat) {
			t.Fatalf("%q accepted", bad)
		}
		for _, b := range raw {
			if b != 0 {
				t.Fatalf("%q was not zeroed", bad)
			}
		}
	}
}

func TestRestoreRequestNeverKeepsThePIN(t *testing.T) {
	c := &Core{ctx: context.Background(), log: zerolog.Nop()}
	params := json.RawMessage(`{"account_id":"messenger:me","pin":"12a456"}`)
	if _, err := c.restoreMessengerHistory(params); !errors.Is(err, networks.ErrHistoryPINFormat) {
		t.Fatalf("err = %v", err)
	}
	for _, b := range params {
		if b != 0 {
			t.Fatal("restore params were not zeroed")
		}
	}
}

func intPtr(n int) *int { return &n }

func TestEncHistoryAttemptsGate(t *testing.T) {
	for _, tc := range []struct {
		attempts  *int
		confirmed bool
		want      error
	}{
		{nil, false, nil},
		{intPtr(5), false, nil},
		{intPtr(3), false, nil},
		{intPtr(2), false, errEncHistoryConfirm},
		{intPtr(1), false, errEncHistoryConfirm},
		{intPtr(2), true, nil},
		{intPtr(1), true, nil},
		{intPtr(0), true, errEncHistoryNoAttempts},
		{intPtr(0), false, errEncHistoryNoAttempts},
	} {
		if got := encHistoryNeedsConfirm(tc.attempts, tc.confirmed); !errors.Is(got, tc.want) && got != tc.want {
			t.Fatalf("attempts %v confirmed %v: got %v want %v", tc.attempts, tc.confirmed, got, tc.want)
		}
	}
}

func TestEncHistoryPacing(t *testing.T) {
	now := time.Date(2026, 12, 2, 23, 0, 0, 0, time.UTC)
	var s encHistoryState
	if s.due(now) != 0 {
		t.Fatal("an idle job must not be due")
	}
	s.start([]int64{11, 12})
	if s.due(now) != 1 || s.Total != 2 {
		t.Fatalf("a new job should run at once: %+v", s)
	}
	s.afterPage(now, 25, false, nil)
	if got := time.UnixMilli(s.due(now)).Sub(now); got != encHistoryGap {
		t.Fatalf("gap = %v", got)
	}
	s.Pages = encHistoryDayCap
	s.Next = 0
	if got := time.UnixMilli(s.due(now)); !got.Equal(time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("the daily cap should wait for the next day, got %v", got)
	}
	tomorrow := now.Add(2 * time.Hour)
	if s.due(tomorrow) != 1 {
		t.Fatal("the cap should reset the next day")
	}
	s.afterPage(tomorrow, 0, false, nil)
	if s.Pages != 1 || s.Day != "2026-12-03" {
		t.Fatalf("day counter = %+v", s)
	}
	s.Paused = true
	if s.due(tomorrow) != 0 {
		t.Fatal("a paused job must not run")
	}
}

func TestEncHistoryProgressAndErrors(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	var s encHistoryState
	s.start([]int64{1, 2, 3})
	s.afterPage(now, 25, false, nil)
	if s.Done != 0 || !s.Reopened || s.Messages != 25 {
		t.Fatalf("mid-chat = %+v", s)
	}
	s.afterPage(now, 10, true, nil)
	if s.Done != 1 || s.Reopened || len(s.Queue) != 2 || s.Queue[0] != 2 {
		t.Fatalf("after chat 1 = %+v", s)
	}
	s.afterPage(now, 0, false, errors.New("provider error"))
	if s.Done != 2 || s.Queue[0] != 3 || !strings.Contains(s.Status, "Continuing") {
		t.Fatalf("an error must move on: %+v", s)
	}
	s.nextChat()
	if s.Active || s.Done != 3 || s.Status != "Restored 35 messages from 3 chats." {
		t.Fatalf("finished = %+v", s)
	}
	s.start(nil)
	if s.Active || s.Total != 0 {
		t.Fatalf("an account without encrypted chats finishes at once: %+v", s)
	}
}

type fakeEncPager struct {
	calls   []int64
	reopens []bool
	results []fakeEncPage
}

type fakeEncPage struct {
	added      int
	done, skip bool
	err        error
}

func (f *fakeEncPager) page(_ context.Context, _ *store.Account, conv int64, reopen bool) (int, bool, bool, error) {
	f.calls = append(f.calls, conv)
	f.reopens = append(f.reopens, reopen)
	r := f.results[0]
	f.results = f.results[1:]
	return r.added, r.done, r.skip, r.err
}

func newEncHistoryCore(t *testing.T, now *time.Time) *Core {
	t.Helper()
	ctx := context.Background()
	db, err := dbutil.NewFromConfig("most", dbutil.Config{PoolConfig: dbutil.PoolConfig{
		Type: "sqlite3-fk-wal", URI: "file:" + filepath.Join(t.TempDir(), "most.db") + "?_txlock=immediate", MaxOpenConns: 5, MaxIdleConns: 1,
	}}, dbutil.ZeroLogger(zerolog.Nop()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	st := store.New(db.RawDB)
	if err = st.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	if err = st.UpsertAccount(ctx, &store.Account{ID: "messenger:me", Network: "messenger", LoginID: "me"}); err != nil {
		t.Fatal(err)
	}
	return &Core{Store: st, ctx: ctx, log: zerolog.Nop(), cfg: Config{Now: func() time.Time { return *now }}}
}

func TestEncHistoryStepRunsOnePacedPageAtATime(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	c := newEncHistoryCore(t, &now)
	var s encHistoryState
	s.start([]int64{7, 8, 9})
	if err := c.saveEncHistory("messenger:me", s); err != nil {
		t.Fatal(err)
	}
	pager := &fakeEncPager{results: []fakeEncPage{
		{added: 25},
		{added: 3, done: true},
		{skip: true},
		{err: errEncHistoryOffline},
		{added: 4, done: true},
	}}
	if wait := c.encHistoryStep(pager); wait != 0 {
		t.Fatalf("first page wait = %v", wait)
	}
	if wait := c.encHistoryStep(pager); wait != encHistoryGap || len(pager.calls) != 1 {
		t.Fatalf("the next page must wait %v, got %v after %d calls", encHistoryGap, wait, len(pager.calls))
	}
	now = now.Add(encHistoryGap)
	c.encHistoryStep(pager) // chat 7 finishes
	now = now.Add(encHistoryGap)
	c.encHistoryStep(pager) // chat 8 is not encrypted
	c.encHistoryStep(pager) // chat 9: the account is offline
	state, _ := c.encHistoryState("messenger:me")
	if state.Queue[0] != 9 || state.Status != "Waiting for the Messenger account to connect." || state.Done != 2 {
		t.Fatalf("offline = %+v", state)
	}
	if wait := c.encHistoryStep(pager); wait != encHistoryOffline {
		t.Fatalf("offline wait = %v", wait)
	}
	now = now.Add(encHistoryOffline)
	c.encHistoryStep(pager)
	state, _ = c.encHistoryState("messenger:me")
	if state.Active || state.Done != 3 || state.Messages != 32 || state.Pages != 3 {
		t.Fatalf("final = %+v", state)
	}
	want := []int64{7, 7, 8, 9, 9}
	wantReopen := []bool{true, false, true, true, true}
	for i := range want {
		if pager.calls[i] != want[i] || pager.reopens[i] != wantReopen[i] {
			t.Fatalf("calls = %v reopens = %v", pager.calls, pager.reopens)
		}
	}
	if wait := c.encHistoryStep(pager); wait != encHistoryIdle || len(pager.calls) != 5 {
		t.Fatal("a finished job must not page again")
	}
}

func TestEncHistoryWaitsWhileTheConnectorIsStopped(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	c := newEncHistoryCore(t, &now)
	room := localmx.RoomIDFor("messenger", networkid.PortalKey{ID: "thread-1", Receiver: "me"})
	conv, _, err := c.Store.EnsureConversation(c.ctx, string(room), "messenger:me", "dm")
	if err != nil {
		t.Fatal(err)
	}
	var s encHistoryState
	s.start([]int64{conv})
	if err = c.saveEncHistory("messenger:me", s); err != nil {
		t.Fatal(err)
	}
	// The connector is enabled but has not started, so the chat cannot be judged yet.
	c.bridges = map[string]*bridgeHandle{"messenger": {}}
	pager := (*coreEncHistoryPager)(c)
	if wait := c.encHistoryStep(pager); wait != 0 {
		t.Fatalf("stopped connector wait = %v", wait)
	}
	state, _ := c.encHistoryState("messenger:me")
	if !state.Active || len(state.Queue) != 1 || state.Queue[0] != conv || state.Done != 0 || state.Pages != 0 ||
		state.Status != "Waiting for the Messenger account to connect." {
		t.Fatalf("a stopped connector must keep the chat queued: %+v", state)
	}
	if wait := c.encHistoryStep(pager); wait != encHistoryOffline {
		t.Fatalf("retry wait = %v", wait)
	}
	// A build without the connector has nothing to wait for: the chat is skipped.
	c.bridges = nil
	now = now.Add(encHistoryOffline)
	c.encHistoryStep(pager)
	state, _ = c.encHistoryState("messenger:me")
	if state.Active || state.Done != 1 || state.Pages != 0 {
		t.Fatalf("a chat without a connector must be skipped: %+v", state)
	}
}

func TestEncHistoryPauseStopsPaging(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	c := newEncHistoryCore(t, &now)
	var s encHistoryState
	s.start([]int64{7})
	_ = c.saveEncHistory("messenger:me", s)
	if _, err := c.handleMessengerHistory("messenger_history.pause", json.RawMessage(`{"account_id":"messenger:me"}`)); err != nil {
		t.Fatal(err)
	}
	pager := &fakeEncPager{}
	if wait := c.encHistoryStep(pager); wait != encHistoryIdle || len(pager.calls) != 0 {
		t.Fatal("a paused job paged")
	}
	out, err := c.handleMessengerHistory("messenger_history.progress", json.RawMessage(`{"account_id":"messenger:me"}`))
	if err != nil {
		t.Fatal(err)
	}
	if p := out.(map[string]any); p["paused"] != true || p["total"] != 1 || p["supported"] != true {
		t.Fatalf("progress = %v", p)
	}
	if _, err := c.handleMessengerHistory("messenger_history.resume", json.RawMessage(`{"account_id":"messenger:me"}`)); err != nil {
		t.Fatal(err)
	}
	pager.results = []fakeEncPage{{added: 1, done: true}}
	c.encHistoryStep(pager)
	if len(pager.calls) != 1 {
		t.Fatal("a resumed job did not page")
	}
}

func TestEncHistoryProgressForOfflineMacAccount(t *testing.T) {
	if _, err := networks.Get("messenger"); err != nil {
		t.Skip("Messenger connector is disabled in this build")
	}
	now := time.Now()
	c := newEncHistoryCore(t, &now)
	c.cfg.MacHost = true
	const id = "messenger:fixture"
	if err := c.Store.UpsertAccount(t.Context(), &store.Account{
		ID: id, Network: "messenger", Kind: "chat", BridgeID: "messenger", LoginID: "fixture",
	}); err != nil {
		t.Fatal(err)
	}
	params := json.RawMessage(`{"account_id":"messenger:fixture"}`)
	raw, err := c.handleMessengerHistory("messenger_history.progress", params)
	if err != nil {
		t.Fatal(err)
	}
	out := raw.(map[string]any)
	if out["supported"] != true || out["connected"] != false {
		t.Fatalf("offline Mac history progress: %v", out)
	}
	_, err = c.handleMessengerHistory("messenger_history.status", params)
	if messengerHistoryErrorCode(err) != "messenger_history_offline" {
		t.Fatalf("offline status had unexpected error class: %v", err)
	}
}

// A failed read of the job's account says nothing about its chats: they stay queued and the job
// waits, instead of every chat being skipped at once.
func TestEncHistoryKeepsChatsQueuedWhenTheAccountCannotBeRead(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	c := newEncHistoryCore(t, &now)
	var s encHistoryState
	s.start([]int64{7, 8})
	if err := c.saveEncHistory("messenger:me", s); err != nil {
		t.Fatal(err)
	}
	// A value the account row cannot be read with stands in for a failing Store read.
	setCreated := func(value any) {
		t.Helper()
		if _, err := c.Store.DB.ExecContext(c.ctx, `UPDATE most_account SET created_ts = ? WHERE id = 'messenger:me'`, value); err != nil {
			t.Fatal(err)
		}
	}
	setCreated("unreadable")
	if _, err := c.Store.GetAccount(c.ctx, "messenger:me"); err == nil {
		t.Fatal("the fixture account is still readable")
	}
	pager := &fakeEncPager{}
	if wait := c.encHistoryStep(pager); wait != encHistoryOffline || len(pager.calls) != 0 {
		t.Fatalf("step with an unreadable account: wait %v, pager calls %v", wait, pager.calls)
	}
	got, err := c.encHistoryState("messenger:me")
	if err != nil || !got.Active || len(got.Queue) != 2 || got.Done != 0 {
		t.Fatalf("the unreadable account lost queued chats: %+v %v", got, err)
	}
	setCreated(1)
	pager.results = []fakeEncPage{{added: 1, done: true}}
	if wait := c.encHistoryStep(pager); wait != 0 || len(pager.calls) != 1 || pager.calls[0] != 7 {
		t.Fatalf("step after the account became readable: wait %v, pager calls %v", wait, pager.calls)
	}
}

// encHistoryLosesPrefs makes the job's state unreadable while its page is with Messenger.
type encHistoryLosesPrefs struct {
	c     *Core
	pages int
}

func (p *encHistoryLosesPrefs) page(context.Context, *store.Account, int64, bool) (int, bool, bool, error) {
	p.pages++
	_, err := p.c.Store.DB.ExecContext(p.c.ctx, `ALTER TABLE most_pref RENAME TO most_pref_away`)
	return 1, false, false, err
}

// A page whose result cannot be recorded still keeps the gap to the next one (safety.md
// "Messenger encrypted history").
func TestEncHistoryWaitsWhenAPageCannotBeRecorded(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	c := newEncHistoryCore(t, &now)
	var s encHistoryState
	s.start([]int64{7})
	if err := c.saveEncHistory("messenger:me", s); err != nil {
		t.Fatal(err)
	}
	pager := &encHistoryLosesPrefs{c: c}
	if wait := c.encHistoryStep(pager); pager.pages != 1 || wait < encHistoryGap {
		t.Fatalf("next page after %v, %d pages sent, want at least %v", wait, pager.pages, encHistoryGap)
	}
}

// A job started right after another ended waits for the gap after the last page.
func TestEncHistoryKeepsTheGapAcrossJobs(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	var s encHistoryState
	s.start([]int64{7})
	s.afterPage(now, 5, true, nil)
	if s.Active || s.due(now) != 0 {
		t.Fatalf("the finished job is still due: %+v", s)
	}
	s.start([]int64{8})
	if got := time.UnixMilli(s.due(now)).Sub(now); got != encHistoryGap {
		t.Fatalf("the next job's first page is due after %v, want %v", got, encHistoryGap)
	}
}

// encHistoryPausesMidPage pauses the job while its page is in flight.
type encHistoryPausesMidPage struct{ c *Core }

func (p encHistoryPausesMidPage) page(context.Context, *store.Account, int64, bool) (int, bool, bool, error) {
	_, err := p.c.handleMessengerHistory("messenger_history.pause", json.RawMessage(`{"account_id":"messenger:me"}`))
	return 1, false, false, err
}

func TestEncHistoryPauseDuringAPageKeepsItsStatus(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	c := newEncHistoryCore(t, &now)
	var s encHistoryState
	s.start([]int64{7})
	if err := c.saveEncHistory("messenger:me", s); err != nil {
		t.Fatal(err)
	}
	c.encHistoryStep(encHistoryPausesMidPage{c})
	state, err := c.encHistoryState("messenger:me")
	if err != nil || !state.Paused || state.Status != encHistoryPaused || state.Messages != 1 || state.Pages != 1 {
		t.Fatalf("paused during a page: %+v, %v", state, err)
	}
}
