package bitchat

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

func TestAnUnansweredHandshakeIsTriedAgainWhileMailWaits(t *testing.T) {
	me, _ := NewIdentity(nil)
	bob, _ := NewIdentity(nil)
	start := time.Now()
	var clock atomic.Int64
	var handshakes atomic.Int32
	n := NewNode(Options{Identity: me, Nickname: "alice", Events: newRecorder(), Log: zerolog.Nop(),
		Now: func() time.Time { return start.Add(time.Duration(clock.Load())) },
		Send: func(_ string, frame []byte) {
			if p, err := Decode(frame); err == nil && p.Type == TypeNoiseHandshake {
				handshakes.Add(1)
			}
		}})
	n.Start()
	defer n.Stop()
	sweepAt := func(at time.Duration) int32 {
		clock.Store(int64(at))
		n.call(n.sweep)
		return handshakes.Load()
	}
	n.LinkUp("bob", 512)
	n.Receive("bob", announceFrame(t, bob, "bob", uint64(start.UnixMilli())))
	n.SendPrivate(bob.PeerID(), "M1", "hello")
	if got := sweepAt(0); got != 1 {
		t.Fatalf("%d handshakes for the first message", got)
	}
	// Bob never answers: 15 seconds, then 30, then 60 pass between the handshakes.
	for _, step := range []struct {
		at   time.Duration
		want int32
	}{{11 * time.Second, 1}, {15 * time.Second, 2}, {26 * time.Second, 2}, {44 * time.Second, 2}, {45 * time.Second, 3},
		{56 * time.Second, 3}, {104 * time.Second, 3}, {105 * time.Second, 4}} {
		if got := sweepAt(step.at); got != step.want {
			t.Fatalf("%d handshakes after %s, want %d", got, step.at, step.want)
		}
	}
	// The wait stops growing at ten minutes.
	at := 105 * time.Second
	for i := 0; i < 8; i++ {
		at += handshakeRetryMax
		sweepAt(at)
	}
	before := handshakes.Load()
	if got := sweepAt(at + handshakeRetryMax); got != before+1 {
		t.Fatalf("%d handshakes ten minutes after the %dth", got, before)
	}
	// Without waiting mail none is sent.
	n.call(func() { delete(n.outbox, bob.PeerID()) })
	if got := sweepAt(at + 5*handshakeRetryMax); got != before+1 {
		t.Fatalf("%d handshakes with nothing to send", got-before-1)
	}
}

func TestWithoutALinkMessagesAndReceiptsWait(t *testing.T) {
	net := newTestNet(t, 512, "alice", "bob")
	a, b := net.nodes["alice"], net.nodes["bob"]
	net.connect("alice", "bob")
	waitFor(t, "announcements", func() bool { return a.knows(b) && b.knows(a) })
	b.SendPrivate(a.ID(), "R1", "hi")
	waitFor(t, "a session", func() bool { return b.hasStatus("R1", "delivered") })
	// The link drops for a moment; both still count as in range, and the session stays.
	a.LinkDown("bob")
	a.SendPrivate(b.ID(), "M1", "during the gap")
	a.SendReadReceipts(b.ID(), []string{"R1"})
	a.call(func() {
		a.sweep()
		if box := a.outbox[b.ID()]; len(box) != 1 || box[0].attempts != 0 {
			t.Errorf("a message without a link used an attempt: %+v", box)
		}
	})
	if a.hasStatus("M1", "sent") {
		t.Fatal("a message shows as sent without a link")
	}
	a.LinkUp("bob", 512)
	a.call(a.sweep)
	waitFor(t, "the message", func() bool { return a.hasStatus("M1", "delivered") })
	waitFor(t, "the receipt", func() bool { return b.hasStatus("R1", "read") })
}

func TestAReadReceiptStartsASessionWhenThePeerReturns(t *testing.T) {
	net := newTestNet(t, 512, "alice", "bob")
	a, b := net.nodes["alice"], net.nodes["bob"]
	// Alice restarted and opens the chat before bob is in range again.
	a.SendReadReceipts(b.ID(), []string{"R1"})
	net.connect("alice", "bob")
	waitFor(t, "the receipt", func() bool { return b.hasStatus("R1", "read") })
}

func TestOnlyOverdueMessagesAreSentAgain(t *testing.T) {
	p := newRestartPair(t)
	to := p.b.ID()
	p.toBob.set(nil) // bob hears nothing from now on
	p.a.SendPrivate(to, "M2", "old")
	p.a.SendPrivate(to, "M3", "new")
	p.a.call(func() {
		box := p.a.outbox[to]
		if len(box) != 2 {
			t.Errorf("%d messages wait", len(box))
			return
		}
		box[0].lastSent = box[0].lastSent.Add(-2 * ackTimeout)
		p.a.sweep()
		if box = p.a.outbox[to]; box[0].attempts != 2 || box[1].attempts != 1 {
			t.Errorf("attempts %d and %d, want 2 and 1", box[0].attempts, box[1].attempts)
		}
	})
}
