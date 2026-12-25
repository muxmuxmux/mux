package bitchat

import (
	"testing"
	"time"

	"github.com/rs/zerolog"
)

func TestTheSweepTimerRunsOnlyWhileThereIsWork(t *testing.T) {
	me, _ := NewIdentity(nil)
	rec := newRecorder()
	n := NewNode(Options{Identity: me, Nickname: "alice", Events: rec, Log: zerolog.Nop()})
	n.Start()
	defer n.Stop()
	next := func() (armed bool, d time.Duration) {
		n.call(func() {}) // the timer is set after each piece of work
		n.call(func() { armed, d = n.sweeper != nil, n.nextSweep() })
		return armed, d
	}
	if armed, d := next(); armed || d != 0 {
		t.Fatalf("an idle node wakes in %s (timer set: %v)", d, armed)
	}
	n.LinkUp("bob", 512)
	if armed, d := next(); !armed || d != sweepEvery {
		t.Fatalf("with a link: %s, timer set: %v", d, armed)
	}
	n.LinkDown("bob")
	if _, d := next(); d != 0 {
		t.Fatalf("after the last link went: %s", d)
	}
	// A message that waits for a peer is only watched for its 24 hours.
	n.SendPrivate(PeerID{9}, "M1", "hello")
	if armed, d := next(); !armed || d != sweepIdleMax {
		t.Fatalf("with a waiting message: %s, timer set: %v", d, armed)
	}
	n.RestoreOutbox(PeerID{9}, "M2", "older", time.Now().Add(5*time.Minute-outboxTTL), 1)
	if _, d := next(); d <= sweepEvery || d > 5*time.Minute {
		t.Fatalf("with a message that expires in five minutes: %s", d)
	}
	// The timer firing expires what is too old, and the node goes on watching the rest.
	n.RestoreOutbox(PeerID{9}, "M3", "too old", time.Now().Add(-outboxTTL-time.Minute), 1)
	n.call(func() {
		n.sweeper.Stop()
		n.sweeper, n.sweepAt = time.NewTimer(0), time.Now()
	})
	waitFor(t, "the old message to expire", func() bool { return hasStatus(rec, "M3", "failed") })
	if armed, d := next(); !armed || d > 5*time.Minute || hasStatus(rec, "M1", "failed") || hasStatus(rec, "M2", "failed") {
		t.Fatalf("after the sweep: %s, timer set: %v, %v", d, armed, rec.status)
	}
}

func TestTheSweepDropsUnfinishedFragments(t *testing.T) {
	me, _ := NewIdentity(nil)
	now := time.Now()
	n := NewNode(Options{Identity: me, Nickname: "alice", Events: newRecorder(), Log: zerolog.Nop(), Now: func() time.Time { return now }})
	n.Start()
	defer n.Stop()
	n.call(func() {
		n.reasm.add(PeerID{9}, &Fragment{Total: 2, OriginalType: TypeMessage, Data: make([]byte, 400)}, n.nowMS())
		if n.nextSweep() != sweepEvery {
			t.Error("unfinished fragments are never looked at again")
		}
		now = now.Add(time.Minute)
		n.sweep()
		if len(n.reasm.m) != 0 || n.nextSweep() != 0 {
			t.Errorf("%d unfinished frames kept after a minute", len(n.reasm.m))
		}
	})
}
