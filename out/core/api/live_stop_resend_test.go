package api

import (
	"testing"
	"time"

	"most/core/store"
)

// A Stop the network did not take is sent again while mux keeps running, so the share the user
// stopped does not stay live on the network until the next start (location-sharing.md "Sending").
// Fictional points only.
func TestLiveShareFailedStopIsSentAgain(t *testing.T) {
	c, fakes := liveTestCore(t)
	if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: "telegram:1", Kind: "chat", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	oldPoll, oldGive := liveLeftoverPoll, liveLeftoverGiveUp
	liveLeftoverPoll, liveLeftoverGiveUp = 5*time.Millisecond, time.Minute
	defer func() { liveLeftoverPoll, liveLeftoverGiveUp = oldPoll, oldGive }()

	info, err := c.beginLiveShare(liveTo("telegram", 1, "tg"), 45, -75, 0)
	if err != nil {
		t.Fatal(err)
	}
	tg := fakes["telegram"]
	liveStopResendFail(tg, true)
	if err := c.stopLiveShare(info.ID); err == nil {
		t.Fatal("a Stop the network refused reported success")
	}
	if len(c.leftoverLiveShares()) != 1 {
		t.Fatal("the unstopped share lost its record")
	}
	// The network takes the stop again: no restart is needed for it to go out.
	liveStopResendFail(tg, false)
	waitUntil(t, func() bool {
		_, _, stops := tg.count()
		return stops == 1 && len(c.leftoverLiveShares()) == 0
	})
	if starts, updates, stops := tg.count(); starts != 1 || updates != 0 || stops != 1 {
		t.Fatalf("starts %d updates %d stops %d: only the stop is sent again", starts, updates, stops)
	}
	if n := c.liveLoc.counts.stopped.Load(); n != 1 {
		t.Fatalf("one stopped share counted %d times", n)
	}
	if len(c.listLiveShares()) != 0 {
		t.Fatal("a share the user stopped runs again")
	}
}

func liveStopResendFail(f *fakeLive, fail bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failStop = fail
}
