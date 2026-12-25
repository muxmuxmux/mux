package bitchat

import (
	"crypto/rand"
	"encoding/hex"
	"testing"
)

func TestFragmentsCrossARelayToASmallerLink(t *testing.T) {
	net := newTestNet(t, 512, "alice", "bob", "carol")
	a, c := net.nodes["alice"], net.nodes["carol"]
	net.connect("alice", "bob")
	// Alice's fragments fill a 512-byte frame, which bob's link to carol cannot carry whole.
	net.mtu = 185
	net.connect("bob", "carol")
	waitFor(t, "relayed announcements", func() bool { return a.knows(c) && c.knows(a) })
	raw := make([]byte, 1500)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	text := hex.EncodeToString(raw)
	if _, err := a.SendPublic(text); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the long message at carol", func() bool {
		return c.rec.snapshot(func(r *recorder) bool { return len(r.public) == 1 && r.public[0] == "alice: "+text })
	})
}
