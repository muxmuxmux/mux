package bitchat

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

func TestTheOldestUnneededPeerIsForgottenAtTheLimit(t *testing.T) {
	me, _ := NewIdentity(nil)
	bob, _ := NewIdentity(nil)
	n := NewNode(Options{Identity: me, Nickname: "alice", Events: newRecorder(), Log: zerolog.Nop()})
	n.Start()
	defer n.Stop()
	id := func(i int) (p PeerID) {
		binary.BigEndian.PutUint32(p[:], uint32(i+1))
		return p
	}
	start := time.Now().Add(-2 * time.Hour)
	n.call(func() {
		for i := 0; i < maxPeers; i++ {
			n.peers[id(i)] = &peer{info: unnamedPeer(id(i)), lastSeen: start.Add(time.Duration(i) * time.Second)}
		}
	})
	// The one heard longest ago still has a message waiting, so the next one goes.
	n.SendPrivate(id(0), "M1", "hello")
	n.Receive("bob", announceFrame(t, bob, "bob", uint64(time.Now().UnixMilli())))
	n.call(func() {
		if len(n.peers) != maxPeers {
			t.Errorf("%d peers, limit %d", len(n.peers), maxPeers)
		}
		if n.peers[bob.PeerID()] == nil || n.peers[id(0)] == nil || n.peers[id(1)] != nil || n.peers[id(2)] == nil {
			t.Error("the wrong peer was forgotten")
		}
	})
}
