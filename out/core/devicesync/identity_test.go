package devicesync

import (
	"net/netip"
	"reflect"
	"testing"
)

func TestSelectLocalCandidate(t *testing.T) {
	candidates := []string{
		"device.example", "192.168.8.2:443", "203.0.113.5", "127.0.0.1", "::", "ff02::1", "fd00::3%wlan0", "::ffff:192.168.8.3%wlan0",
		"192.168.8.4", "::ffff:192.168.8.5", "100.64.0.5", "fd00::5",
	}
	var checked []netip.Addr
	owned := netip.MustParseAddr("192.168.8.5")
	got := selectLocalCandidate(candidates, func(ip netip.Addr) bool {
		checked = append(checked, ip)
		return ip == owned
	})
	if got != owned.String() {
		t.Fatal("expected the first eligible, bindable candidate")
	}
	if want := []netip.Addr{netip.MustParseAddr("192.168.8.4"), owned}; !reflect.DeepEqual(checked, want) {
		t.Fatal("validation or host candidate order was bypassed")
	}

	for _, fallback := range []string{"100.64.0.5", "fd00::5"} {
		ip := netip.MustParseAddr(fallback)
		got := selectLocalCandidate(candidates, func(addr netip.Addr) bool { return addr == ip })
		if got != fallback {
			t.Fatal("eligible VPN candidate was lost")
		}
	}
	if got := selectLocalCandidate(candidates, func(netip.Addr) bool { return false }); got != "" {
		t.Fatal("unowned candidates must leave the address empty for interface discovery")
	}
	if got := selectLocalCandidate(nil, func(netip.Addr) bool {
		t.Fatal("empty candidate list must not attempt a bind")
		return false
	}); got != "" {
		t.Fatal("empty candidate list must leave the address empty for interface discovery")
	}
}

func TestLocalCandidateBindBudget(t *testing.T) {
	candidates := make([]string, 33)
	for i := range candidates {
		candidates[i] = "192.168.8.4"
	}
	attempts := 0
	got := selectLocalCandidate(candidates, func(netip.Addr) bool {
		attempts++
		return attempts > 32
	})
	if got != "" || attempts != 32 {
		t.Fatalf("expected interface discovery after 32 bind attempts, got %d attempts", attempts)
	}
}

func TestCanBindLocalIP(t *testing.T) {
	if !canBindLocalIP(netip.MustParseAddr("127.0.0.1")) {
		t.Fatal("could not bind the loopback fixture")
	}
	if canBindLocalIP(netip.MustParseAddr("203.0.113.5")) {
		t.Fatal("bound an unassigned documentation address")
	}
}
