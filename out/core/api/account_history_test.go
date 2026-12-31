package api

import (
	"encoding/json"
	"testing"
	"time"

	"most/core/store"
)

func TestAccountHistoryInheritsWithoutAddingAutomaticWork(t *testing.T) {
	defaults := historySettings(nil)
	state := accountHistoryState{}
	if defaults.Mode != "on_demand" || state.due(defaults) != 0 {
		t.Fatal("existing accounts should retain their automatic behavior")
	}
	defaults = historyDefaultSettings{Mode: "weekly", Changed: 100}
	if got := state.due(defaults); got != 100+historyInterval.Milliseconds() {
		t.Fatalf("inherited weekly due = %d", got)
	}
	state.Mode = "off"
	state.Manual, state.Requested = 31, 200
	if state.due(defaults) != 0 {
		t.Fatal("off must pause queued history")
	}
	state.Mode = "on_demand"
	if state.due(defaults) != 200 {
		t.Fatal("on-demand should run only its explicit request")
	}
	state.Retry = time.Hour.Milliseconds()
	if state.due(defaults) != state.Retry {
		t.Fatal("retry backoff must be respected")
	}
	state.Manual = 0
	if state.due(defaults) != 0 {
		t.Fatal("the override must prevent inherited weekly history")
	}
}

func TestOlderHistoryOnlyExposesVerifiedBackwardAdapters(t *testing.T) {
	for network, want := range map[string]bool{
		"matrix": true, "reddit": true, "irc": false, "signal": false, "gmail": false,
		"whatsapp": false, "googlechat": false, "telegram": false, "": false,
	} {
		if got := supportsOlderHistory(network); got != want {
			t.Fatalf("%q history support = %v", network, got)
		}
	}
}

// accountHistoryFixture adds a chat account with one chat that holds a message, and returns the
// chat. No connector runs for it, so every provider read of its older history fails.
func accountHistoryFixture(t *testing.T, c *Core, accountID, network, native string) int64 {
	t.Helper()
	if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: accountID, Kind: "chat", Network: network, State: "CONNECTED"}); err != nil {
		t.Fatal(err)
	}
	id, _, err := c.Store.EnsureConversation(c.ctx, native, accountID, "group")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Store.InsertItem(c.ctx, &store.Item{AccountID: accountID, ConversationID: id, Kind: "message",
		NativeID: native + "/1", TS: c.now().Add(-time.Hour).UnixMilli(), Summary: "hi"}, true); err != nil {
		t.Fatal(err)
	}
	return id
}

type accountHistoryReply struct {
	Supported bool   `json:"supported"`
	Mode      string `json:"mode"`
	Effective string `json:"effective"`
	Status    string `json:"status"`
	Pending   bool   `json:"pending"`
}

func accountHistoryOf(t *testing.T, c *Core, accountID string) accountHistoryReply {
	t.Helper()
	var reply accountHistoryReply
	if err := json.Unmarshal(call(t, c, "account_history.get", map[string]any{"account_id": accountID}), &reply); err != nil {
		t.Fatal(err)
	}
	return reply
}

func accountHistorySaved(t *testing.T, c *Core, accountID string) accountHistoryState {
	t.Helper()
	raw, err := c.Store.Prefs(c.ctx, historyScope)
	if err != nil {
		t.Fatal(err)
	}
	return historyState(raw, accountID)
}

// accountHistoryIdle waits for a running history pass to end.
func accountHistoryIdle(t *testing.T, c *Core) {
	t.Helper()
	waitUntil(t, func() bool {
		c.historyMu.Lock()
		defer c.historyMu.Unlock()
		return !c.historyRunning
	})
}

// TestAccountHistoryRequestRetriesHourlyAndGivesUp: a requested page that cannot be read is tried
// again an hour later, and the request is dropped after the third failure with nothing left due.
func TestAccountHistoryRequestRetriesHourlyAndGivesUp(t *testing.T) {
	clock := newTestClock(time.Now())
	c, _ := newBareCoreWith(t, clock.Now, nil)
	chat := accountHistoryFixture(t, c, "matrix:1", "matrix", "!older:example.com")
	other := accountHistoryFixture(t, c, "reddit:1", "reddit", "!other:example.com")
	accountHistoryFixture(t, c, "signal:1", "signal", "!signal:example.com")

	if got := accountHistoryOf(t, c, "signal:1"); got.Supported {
		t.Fatalf("a network without older history: %+v", got)
	}
	if msg := callErr(c, "account_history.set", map[string]any{"account_id": "signal:1", "mode": "weekly"}); msg == "" {
		t.Fatal("a mode was saved for a network without older history")
	}
	if got := accountHistoryOf(t, c, "matrix:1"); !got.Supported || got.Mode != "" || got.Effective != "on_demand" || got.Pending {
		t.Fatalf("before any request: %+v", got)
	}
	if msg := callErr(c, "account_history.pull", map[string]any{"account_id": "matrix:1", "conversation_id": other}); msg == "" {
		t.Fatal("another account's chat was accepted")
	}
	if due := c.nextAccountHistoryDue(); due != 0 {
		t.Fatalf("due with nothing requested: %d", due)
	}

	call(t, c, "account_history.pull", map[string]any{"account_id": "matrix:1", "conversation_id": chat})
	if msg := callErr(c, "account_history.pull", map[string]any{"account_id": "matrix:1", "conversation_id": chat}); msg == "" {
		t.Fatal("a second request was queued behind the first")
	}
	// The request runs at once and fails: no connector is loaded for the account.
	for attempt := 1; attempt <= 2; attempt++ {
		waitUntil(t, func() bool { return accountHistorySaved(t, c, "matrix:1").Attempts == attempt })
		state := accountHistorySaved(t, c, "matrix:1")
		retry := clock.Now().Add(historyRetry).UnixMilli()
		if state.Manual != chat || state.Retry != retry || c.nextAccountHistoryDue() != retry {
			t.Fatalf("attempt %d: %+v, due %d, want a retry at %d", attempt, state, c.nextAccountHistoryDue(), retry)
		}
		if got := accountHistoryOf(t, c, "matrix:1"); !got.Pending || got.Status != "Could not load older history. Will retry when the account is available." {
			t.Fatalf("attempt %d: %+v", attempt, got)
		}
		// Nothing runs before the retry time.
		accountHistoryIdle(t, c)
		clock.Advance(historyRetry - time.Second)
		c.runAccountHistory()
		accountHistoryIdle(t, c)
		if got := accountHistorySaved(t, c, "matrix:1").Attempts; got != attempt {
			t.Fatalf("attempt %d ran again before its retry time: %d attempts", attempt, got)
		}
		clock.Advance(time.Second)
		c.runAccountHistory()
	}
	waitUntil(t, func() bool { return accountHistorySaved(t, c, "matrix:1").Manual == 0 })
	if state := accountHistorySaved(t, c, "matrix:1"); state.Attempts != 0 || state.Retry != 0 || state.Requested != 0 {
		t.Fatalf("after giving up: %+v", state)
	}
	if got := accountHistoryOf(t, c, "matrix:1"); got.Pending || got.Status != "Could not load older history. Check the connection and try again." {
		t.Fatalf("after giving up: %+v", got)
	}
	if due := c.nextAccountHistoryDue(); due != 0 {
		t.Fatalf("due after giving up: %d", due)
	}
}

// TestAccountHistoryModes: an account inherits the default mode until it has its own, Off drops a
// queued request and refuses new ones, and a weekly pass takes its slot before it reads anything,
// so a pass that fails is not tried again until the next week.
func TestAccountHistoryModes(t *testing.T) {
	clock := newTestClock(time.Now())
	c, _ := newBareCoreWith(t, clock.Now, nil)
	chat := accountHistoryFixture(t, c, "matrix:1", "matrix", "!older:example.com")

	if msg := callErr(c, "account_history.set", map[string]any{"mode": "daily"}); msg == "" {
		t.Fatal("an unknown default mode was saved")
	}
	if msg := callErr(c, "account_history.set", map[string]any{"account_id": "matrix:1", "mode": "daily"}); msg == "" {
		t.Fatal("an unknown account mode was saved")
	}
	call(t, c, "account_history.set", map[string]any{"mode": "off"})
	if got := accountHistoryOf(t, c, "matrix:1"); got.Mode != "" || got.Effective != "off" {
		t.Fatalf("inherited Off: %+v", got)
	}
	if msg := callErr(c, "account_history.pull", map[string]any{"account_id": "matrix:1", "conversation_id": chat}); msg == "" {
		t.Fatal("a request was queued while older history is off")
	}

	// The account's own mode wins over the default; turning it off drops what was queued.
	call(t, c, "account_history.set", map[string]any{"account_id": "matrix:1", "mode": "on_demand"})
	call(t, c, "account_history.pull", map[string]any{"account_id": "matrix:1", "conversation_id": chat})
	waitUntil(t, func() bool { return accountHistorySaved(t, c, "matrix:1").Attempts == 1 })
	call(t, c, "account_history.set", map[string]any{"account_id": "matrix:1", "mode": "off"})
	if state := accountHistorySaved(t, c, "matrix:1"); state.Manual != 0 || state.Retry != 0 || state.Attempts != 0 || state.Status != "" {
		t.Fatalf("Off kept the queued request: %+v", state)
	}
	if due := c.nextAccountHistoryDue(); due != 0 {
		t.Fatalf("due while off: %d", due)
	}

	// Weekly: first due a week after the choice.
	call(t, c, "account_history.set", map[string]any{"account_id": "matrix:1", "mode": "weekly"})
	first := clock.Now().Add(historyInterval).UnixMilli()
	if due := c.nextAccountHistoryDue(); due != first {
		t.Fatalf("first weekly pass due %d, want %d", due, first)
	}
	accountHistoryIdle(t, c)
	clock.Advance(historyInterval)
	c.runAccountHistory()
	waitUntil(t, func() bool { return accountHistorySaved(t, c, "matrix:1").Status != "" })
	state := accountHistorySaved(t, c, "matrix:1")
	next := clock.Now().Add(historyInterval).UnixMilli()
	if state.Next != next || state.Cursor != chat || state.Manual != 0 || state.Attempts != 0 ||
		state.Status != "Could not load older history on the last weekly pass." {
		t.Fatalf("after a failed weekly pass: %+v, want the next pass at %d", state, next)
	}
	if due := c.nextAccountHistoryDue(); due != next {
		t.Fatalf("next weekly pass due %d, want %d", due, next)
	}
}
