package api

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/networks"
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

// A stop the network keeps refusing is tried less and less often; one that gets no answer, as while
// the phone is offline, is tried at every pass.
func TestLiveShareRefusedStopIsTriedLessOften(t *testing.T) {
	c, _ := liveTestCore(t)
	oldPoll, oldGive := liveLeftoverPoll, liveLeftoverGiveUp
	liveLeftoverPoll, liveLeftoverGiveUp = time.Millisecond, time.Minute
	defer func() { liveLeftoverPoll, liveLeftoverGiveUp = oldPoll, oldGive }()
	for _, tc := range []struct {
		name string
		err  error
		want []int
	}{
		{"refused", networks.LiveRefusedError{Err: errors.New("refused")}, []int{1, 2, 4, 8, 16}},
		{"no answer", errors.New("engine was closed"), []int{1, 2, 3, 4, 5}},
	} {
		pass := 0
		var tries []int
		c.liveLoc.senderOf = func(string) *networks.LiveSender { // asked once a pass
			pass++
			return &networks.LiveSender{Stop: func(context.Context, *bridgev2.UserLogin, networkid.PortalKey, networkid.MessageID) error {
				if tries = append(tries, pass); len(tries) < 5 {
					return tc.err
				}
				return nil
			}}
		}
		stopped := 0
		c.sendRecordedLiveStops(map[string]liveShareRecord{"live-1": {Network: "telegram", AccountID: "telegram:1", PortalID: "room", Msg: "m"}},
			func() { stopped++ })
		if !slices.Equal(tries, tc.want) || stopped != 1 {
			t.Fatalf("%s: tried in passes %v, want %v; stopped %d times", tc.name, tries, tc.want, stopped)
		}
	}
}
