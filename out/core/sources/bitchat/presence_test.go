package bitchat

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

// seenCounter counts the peer reports a node makes.
type seenCounter struct {
	*recorder
	seen atomic.Int32
}

func (s *seenCounter) PeerSeen(p PeerInfo) {
	s.seen.Add(1)
	s.recorder.PeerSeen(p)
}

// announceFrame is a signed announcement of id under nickname, as heard directly.
func announceFrame(t *testing.T, id *Identity, nickname string, ts uint64) []byte {
	t.Helper()
	payload, err := (&Announcement{Nickname: nickname, NoiseKey: id.NoisePublic, SigningKey: id.SigningPublic()}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	p := &Packet{Version: 1, Type: TypeAnnounce, TTL: DefaultTTL, Timestamp: ts, Sender: id.PeerID(), Payload: payload}
	if err = id.Sign(p); err != nil {
		t.Fatal(err)
	}
	frame, err := p.Encode(false)
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

func TestRepeatedAnnouncementWithACleanedNicknameIsReportedOnce(t *testing.T) {
	me, _ := NewIdentity(nil)
	bob, _ := NewIdentity(nil)
	for name, nickname := range map[string]string{
		"too long":           strings.Repeat("b", 40),
		"control characters": "bob\x07\n",
		"empty":              "",
	} {
		t.Run(name, func(t *testing.T) {
			rec := &seenCounter{recorder: newRecorder()}
			n := NewNode(Options{Identity: me, Nickname: "alice", Events: rec, Log: zerolog.Nop()})
			n.Start()
			defer n.Stop()
			ts := uint64(time.Now().UnixMilli())
			// The stored nickname is the cleaned one; the same announcement again is not a rename.
			for i := uint64(0); i < 3; i++ {
				n.Receive("bob", announceFrame(t, bob, nickname, ts+i))
			}
			peers := n.Peers()
			if len(peers) != 1 || peers[0].Nickname != sanitizeNick(nickname) {
				t.Fatalf("peers %+v", peers)
			}
			if got := rec.seen.Load(); got != 1 {
				t.Fatalf("an unchanged peer was reported %d times", got)
			}
			// A new nickname is still reported.
			n.Receive("bob", announceFrame(t, bob, "robert", ts+10))
			if peers = n.Peers(); rec.seen.Load() != 2 || peers[0].Nickname != "robert" {
				t.Fatalf("a rename was reported %d times in all: %+v", rec.seen.Load(), peers)
			}
		})
	}
}

func TestFragmentedAnnouncementIsDirectOnlyFromItsOwnLink(t *testing.T) {
	// Links this small split every announcement into fragments; bob relays alice's to carol.
	net := newTestNet(t, 120, "alice", "bob", "carol")
	a, b, c := net.nodes["alice"], net.nodes["bob"], net.nodes["carol"]
	net.connect("alice", "bob")
	net.connect("bob", "carol")
	waitFor(t, "relayed announcements", func() bool { return c.knows(a) && c.knows(b) && a.knows(c) })
	direct := map[PeerID]bool{}
	for _, p := range c.Peers() {
		direct[p.ID] = p.Direct
	}
	if !direct[b.ID()] {
		t.Error("bob, on carol's own link, is not direct")
	}
	if direct[a.ID()] {
		t.Error("alice, heard through bob, counts as direct on carol's link to bob")
	}
}
