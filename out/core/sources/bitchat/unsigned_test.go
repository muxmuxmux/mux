package bitchat

import (
	"slices"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

// An unsigned public message is shown while its sender's signing key is unknown, and dropped once an
// announcement gave the key (bitchat.md "Protocol").
func TestUnsignedPublicMessageFromAPeerWithAKnownKeyIsDropped(t *testing.T) {
	me, _ := NewIdentity(nil)
	bob, _ := NewIdentity(nil)
	rec := newRecorder()
	n := NewNode(Options{Identity: me, Nickname: "alice", Events: rec, Log: zerolog.Nop()})
	n.Start()
	defer n.Stop()
	unsigned := func(text string, ts uint64) {
		t.Helper()
		frame, err := (&Packet{Version: 1, Type: TypeMessage, TTL: 3, Timestamp: ts, Sender: bob.PeerID(), Payload: []byte(text)}).Encode(false)
		if err != nil {
			t.Fatal(err)
		}
		n.Receive("carol", frame)
	}
	ts := uint64(time.Now().UnixMilli())
	unsigned("before", ts)
	n.Receive("carol", announceFrame(t, bob, "bob", ts+1))
	unsigned("after", ts+2)
	n.call(func() {})
	rec.snapshot(func(r *recorder) bool {
		if want := []string{unnamedPeer(bob.PeerID()).Nickname + ": before"}; !slices.Equal(r.public, want) {
			t.Errorf("public messages %q, want %q", r.public, want)
		}
		return true
	})
}
