package api

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"

	"most/core/store"
)

// A leftover timed share whose end has passed is forgotten without a stop and without waiting for
// its account: the network ended it at its period (location-sharing.md "Sending"). One still
// inside its period keeps waiting. Fictional accounts only.
func TestLeftoverLiveSharePastItsEndIsForgotten(t *testing.T) {
	c, fakes := liveTestCore(t)
	if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: "telegram:1", Kind: "chat", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	// The account stays disconnected, so no stop can go out in this pass.
	c.liveLoc.loginOf = func(string, string) *bridgev2.UserLogin { return nil }
	rec := func(until time.Time) string {
		return fmt.Sprintf(`{"network":"telegram","account_id":"telegram:1","portal_id":"room","msg":"tg-msg","conversation_id":1,"until_ts":%d}`,
			until.UnixMilli())
	}
	now := time.Now()
	for id, until := range map[string]time.Time{"live-ended": now.Add(-time.Minute), "live-running": now.Add(time.Hour)} {
		if err := c.Store.SetPref(c.ctx, liveShareScope, id, rec(until)); err != nil {
			t.Fatal(err)
		}
	}
	oldGive := liveLeftoverGiveUp
	liveLeftoverGiveUp = 0 // one pass
	defer func() { liveLeftoverGiveUp = oldGive }()
	c.stopLeftoverLiveShares(c.leftoverLiveShares())

	left := c.leftoverLiveShares()
	if _, running := left["live-running"]; !running || len(left) != 1 {
		t.Fatalf("only the share inside its period stays recorded: %v", left)
	}
	if _, _, stops := fakes["telegram"].count(); stops != 0 {
		t.Fatalf("%d stops went out for a share the network had ended", stops)
	}
}

// A timed share's record carries its end; a share that runs until stopped has none.
func TestLiveShareRecordCarriesItsEnd(t *testing.T) {
	c, _ := liveTestCore(t)
	timed, err := c.beginLiveShare(liveTo("telegram", 1, "tg-a"), 45, -75, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	open, err := c.beginLiveShare(liveTo("telegram", 2, "tg-b"), 45, -75, 0)
	if err != nil {
		t.Fatal(err)
	}
	prefs, err := c.Store.Prefs(c.ctx, liveShareScope)
	if err != nil {
		t.Fatal(err)
	}
	until := func(id string) (float64, bool) {
		t.Helper()
		var rec map[string]any
		if err := json.Unmarshal([]byte(prefs[id]), &rec); err != nil {
			t.Fatal(err)
		}
		v, ok := rec["until_ts"].(float64)
		return v, ok
	}
	if v, ok := until(timed.ID); !ok || int64(v) != timed.UntilTS || timed.UntilTS == 0 {
		t.Fatalf("a timed share's record has end %v, the share %d", v, timed.UntilTS)
	}
	if v, ok := until(open.ID); ok {
		t.Fatalf("a share until stopped has an end in its record: %v", v)
	}
}
