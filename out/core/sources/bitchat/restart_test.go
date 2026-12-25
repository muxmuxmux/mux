package bitchat

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

// wire carries one node's frames to whichever node currently is its neighbour.
type wire struct {
	mu   sync.Mutex
	node *Node
	link string
}

func (w *wire) set(n *Node) {
	w.mu.Lock()
	w.node = n
	w.mu.Unlock()
}

func (w *wire) deliver(frame []byte) {
	w.mu.Lock()
	n := w.node
	w.mu.Unlock()
	if n != nil {
		n.Receive(w.link, frame)
	}
}

func hasStatus(rec *recorder, id, status string) bool {
	return rec.snapshot(func(r *recorder) bool {
		for _, s := range r.status[id] {
			if s == status {
				return true
			}
		}
		return false
	})
}

// restartPair is alice and bob on one link, where bob can be replaced by a new node with the same
// identity.
type restartPair struct {
	t              *testing.T
	a, b           *Node
	recA, recB     *recorder
	idB            *Identity
	toAlice, toBob *wire
	bobCrashed     *atomic.Bool
	linkedAt       time.Time
}

func (p *restartPair) start(id *Identity, nick string, rec *recorder, send func([]byte)) *Node {
	n := NewNode(Options{Identity: id, Nickname: nick, Events: rec, Log: zerolog.Nop(),
		JitterMin: time.Millisecond, JitterMax: 5 * time.Millisecond,
		Send: func(_ string, frame []byte) { send(frame) }})
	n.Start()
	p.t.Cleanup(n.Stop)
	return n
}

func (p *restartPair) startBob() {
	crashed := &atomic.Bool{}
	p.bobCrashed, p.recB = crashed, newRecorder()
	p.b = p.start(p.idB, "bob", p.recB, func(frame []byte) {
		if !crashed.Load() {
			p.toAlice.deliver(frame)
		}
	})
	p.toBob.set(p.b)
	// Both ends see the link come up. Alice announces within half a second of that, and not again
	// within her announcement spacing, so a restart waits that out.
	time.Sleep(time.Until(p.linkedAt.Add(minAnnounceSpacing + 500*time.Millisecond)))
	p.b.LinkUp("alice", 512)
	p.a.LinkUp("bob", 512)
	p.linkedAt = time.Now()
	recA, recB, a, b := p.recA, p.recB, p.a.ID(), p.b.ID()
	waitFor(p.t, "alice to hear bob", func() bool { return recA.snapshot(func(r *recorder) bool { _, ok := r.peers[b]; return ok }) })
	waitFor(p.t, "bob to hear alice", func() bool { return recB.snapshot(func(r *recorder) bool { _, ok := r.peers[a]; return ok }) })
}

// restartBob replaces bob as an app that died does: no leave is sent, and the new node has the
// same identity and no sessions, while alice keeps the session she had.
func (p *restartPair) restartBob() {
	p.bobCrashed.Store(true)
	p.toBob.set(nil)
	p.b.Stop()
	p.startBob()
}

func newRestartPair(t *testing.T) *restartPair {
	idA, _ := NewIdentity(nil)
	idB, _ := NewIdentity(nil)
	p := &restartPair{t: t, idB: idB, recA: newRecorder(), toAlice: &wire{link: "bob"}, toBob: &wire{link: "alice"}}
	p.a = p.start(idA, "alice", p.recA, p.toBob.deliver)
	p.toAlice.set(p.a)
	p.startBob()
	p.a.SendPrivate(p.b.ID(), "M1", "before")
	waitFor(t, "a message before the restart", func() bool { return hasStatus(p.recA, "M1", "delivered") })
	return p
}

func TestPrivateMessagesReachAPeerThatRestarted(t *testing.T) {
	p := newRestartPair(t)
	p.restartBob()
	// The second message reaches bob while his new handshake is under way.
	p.a.SendPrivate(p.b.ID(), "M2", "after")
	p.a.SendPrivate(p.b.ID(), "M3", "again")
	waitFor(t, "the messages sent after the restart", func() bool {
		return hasStatus(p.recA, "M2", "delivered") && hasStatus(p.recA, "M3", "delivered")
	})
	if !p.recB.snapshot(func(r *recorder) bool { return len(r.private) == 2 }) {
		t.Fatalf("bob has %v", p.recB.private)
	}
	// The new session carries the other direction too.
	p.b.SendPrivate(p.a.ID(), "R1", "reply")
	waitFor(t, "the reply", func() bool { return hasStatus(p.recB, "R1", "delivered") })
}

func TestBothSidesSendAfterOneRestarted(t *testing.T) {
	p := newRestartPair(t)
	p.restartBob()
	// Bob starts a session for his message while alice still sends on the old one.
	p.a.SendPrivate(p.b.ID(), "M2", "from alice")
	p.b.SendPrivate(p.a.ID(), "R1", "from bob")
	waitFor(t, "both messages", func() bool {
		return hasStatus(p.recA, "M2", "delivered") && hasStatus(p.recB, "R1", "delivered")
	})
}
