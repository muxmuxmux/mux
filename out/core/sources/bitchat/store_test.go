package bitchat

import (
	"testing"
	"time"
)

// overdue makes a node's messages to a peer look sent long ago and sweeps, as after ackTimeout.
func overdue(n *Node, to PeerID) {
	n.call(func() {
		for _, m := range n.outbox[to] {
			m.lastSent = m.lastSent.Add(-2 * ackTimeout)
		}
		n.sweep()
	})
}

func TestAPrivateMessageThatWasNotStoredIsNotAcknowledged(t *testing.T) {
	net := newTestNet(t, 512, "alice", "bob")
	a, b := net.nodes["alice"], net.nodes["bob"]
	net.connect("alice", "bob")
	waitFor(t, "announcements", func() bool { return a.knows(b) && b.knows(a) })
	b.rec.mu.Lock()
	b.rec.refuse = 1
	b.rec.mu.Unlock()
	a.SendPrivate(b.ID(), "M1", "keep me")
	waitFor(t, "bob to fail to store it", func() bool { return b.rec.snapshot(func(r *recorder) bool { return r.refuse == 0 }) })
	time.Sleep(100 * time.Millisecond)
	if a.hasStatus("M1", "delivered") {
		t.Fatal("a message bob does not have shows as delivered")
	}
	overdue(a.Node, b.ID())
	waitFor(t, "the second copy", func() bool { return a.hasStatus("M1", "delivered") })
	if !b.rec.snapshot(func(r *recorder) bool { return len(r.private) == 1 && r.private[0] == "keep me" }) {
		t.Fatalf("bob has %q", b.rec.private)
	}
}
