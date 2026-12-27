package bitchat

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

func TestAPacketOfAnAbandonedHandshakeDoesNotEndTheNextSession(t *testing.T) {
	me, _ := NewIdentity(nil)
	alice, _ := NewIdentity(nil)
	replies := make(chan []byte, 8)
	n := NewNode(Options{Identity: me, Nickname: "bob", Events: newRecorder(), Log: zerolog.Nop(),
		Send: func(_ string, frame []byte) {
			if p, err := Decode(frame); err == nil && p.Type == TypeNoiseHandshake {
				replies <- p.Payload
			}
		}})
	n.Start()
	defer n.Stop()
	n.LinkUp("alice", 512)
	ts, to := uint64(time.Now().UnixMilli()), me.PeerID()
	send := func(typ uint8, payload []byte) {
		t.Helper()
		ts++
		p := &Packet{Version: 1, Type: typ, TTL: DefaultTTL, Timestamp: ts, Sender: alice.PeerID(), Recipient: &to, Payload: payload}
		frame, err := p.Encode(true)
		if err != nil {
			t.Fatal(err)
		}
		n.Receive("alice", frame)
	}
	// handshake runs alice's side of a new handshake and returns its last message, not sent yet.
	handshake := func() (s *session, last []byte) {
		t.Helper()
		s, err := newSession(alice, true, rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		first, err := s.write()
		if err != nil {
			t.Fatal(err)
		}
		send(TypeNoiseHandshake, first)
		select {
		case reply := <-replies:
			if err = s.read(reply); err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the handshake was not answered")
		}
		if last, err = s.write(); err != nil {
			t.Fatal(err)
		}
		return s, last
	}
	// The last message of the first handshake is lost, and a packet of that session arrives.
	old, _ := handshake()
	sealed, err := old.encrypt([]byte{NoiseDelivered, 'x'})
	if err != nil {
		t.Fatal(err)
	}
	send(TypeNoiseEncrypted, sealed)
	// Alice starts over within the time a handshake may take.
	_, last := handshake()
	send(TypeNoiseHandshake, last)
	n.call(func() {
		if s := n.sessions[alice.PeerID()]; s == nil || !s.established() {
			t.Error("the new session was dropped over a packet of the abandoned one")
		}
	})
}
