package bonjour

import (
	"net"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

// TestMovedHostReplacesItsAddress hears a peer announce itself again from a new address: the old
// one goes, while several addresses announced together, in one packet or in quick succession, stay.
func TestMovedHostReplacesItsAddress(t *testing.T) {
	bus := &memBus{}
	n := newMDNSNode(bus.open(true), Service{Instance: "alice@laptop", Host: "laptop"}, zerolog.Nop(), nil)
	now := time.Now()
	n.now = func() time.Time { return now }
	announce := func(last ...byte) {
		self := Service{Instance: "bob@desk", Host: "desk", Port: 6000}
		for _, b := range last {
			self.IPv4 = append(self.IPv4, net.IPv4(192, 0, 2, b))
		}
		n.learn(newMDNSNode(bus.open(true), self, zerolog.Nop(), nil).announcement(false))
	}
	addrs := func(want ...byte) {
		t.Helper()
		p := n.Peer("bob@desk")
		if p == nil || len(p.Addrs) != len(want) {
			t.Fatalf("peer = %+v, want addresses %v", p, want)
		}
		for i, b := range want {
			if !p.Addrs[i].Equal(net.IPv4(192, 0, 2, b)) {
				t.Fatalf("addresses = %v, want %v", p.Addrs, want)
			}
		}
	}
	announce(11, 12)
	addrs(11, 12)
	now = now.Add(500 * time.Millisecond)
	announce(13)
	addrs(11, 12, 13)
	now = now.Add(time.Minute)
	announce(21)
	addrs(21)
}
