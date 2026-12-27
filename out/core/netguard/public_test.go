package netguard

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"
)

func TestPublicIPAcceptsOnlyGlobalAddresses(t *testing.T) {
	for _, s := range []string{"1.1.1.1", "8.8.8.8", "::ffff:8.8.8.8", "2606:4700:4700::1111"} {
		if !PublicIP(netip.MustParseAddr(s)) {
			t.Errorf("%s is a public address", s)
		}
	}
	if PublicIP(netip.Addr{}) {
		t.Error("the zero address passed")
	}
	for _, s := range []string{
		// This host, private networks, shared address space, loopback and link-local.
		"0.0.0.0", "0.1.2.3", "10.0.0.1", "100.64.0.1", "100.127.255.254", "127.0.0.1", "169.254.169.254",
		"172.16.0.1", "172.31.255.254", "192.168.1.1",
		// Protocol assignments, documentation, relay, benchmarking, multicast and reserved.
		"192.0.0.1", "192.0.2.1", "192.88.99.1", "198.18.0.1", "198.19.255.254", "198.51.100.1", "203.0.113.1",
		"224.0.0.1", "240.0.0.1", "255.255.255.255",
		// The same destinations written as IPv6.
		"::", "::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "::ffff:169.254.169.254", "::7f00:1",
		"64:ff9b::7f00:1", "64:ff9b:1::a00:1", "2002:7f00:1::1", "2002:a00:1::1",
		// Discard, Teredo and the special 2001::/23 block, documentation, unique local, link-local, multicast.
		"100::1", "2001::1", "2001:db8::1", "fc00::1", "fd12:3456:789a::1", "fe80::1", "ff02::1",
		// A zone names an interface of this device.
		"fe80::1%lo0", "2606:4700:4700::1111%lo0",
	} {
		if PublicIP(netip.MustParseAddr(s)) {
			t.Errorf("%s passed as a public address", s)
		}
	}
}

// Behind a NAT64 resolver an IPv4-only site resolves to its address and a synthesized copy of it.
func TestPublicTargetsLeaveOutNAT64Copies(t *testing.T) {
	for name, tc := range map[string]struct {
		resolved, want []string
	}{
		"both kinds":              {[]string{"2606:4700:4700::1111", "1.1.1.1"}, []string{"2606:4700:4700::1111", "1.1.1.1"}},
		"NAT64 copy":              {[]string{"64:ff9b::101:101", "1.1.1.1"}, []string{"1.1.1.1"}},
		"only a NAT64 copy":       {[]string{"64:ff9b::101:101"}, nil},
		"NAT64 of a private host": {[]string{"1.1.1.1", "64:ff9b::a00:1"}, nil},
		"one private address":     {[]string{"1.1.1.1", "10.0.0.1"}, nil},
	} {
		var resolved, want []netip.Addr
		for _, s := range tc.resolved {
			resolved = append(resolved, netip.MustParseAddr(s))
		}
		for _, s := range tc.want {
			want = append(want, netip.MustParseAddr(s))
		}
		if got := publicTargets(resolved); !slices.Equal(got, want) {
			t.Errorf("%s: targets = %v, want %v", name, got, want)
		}
	}
}

func TestDialPublicNeverConnectsToThisDevice(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan struct{})
	go func() {
		if conn, err := listener.Accept(); err == nil {
			conn.Close()
			close(accepted)
		}
	}()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, address := range []string{"127.0.0.1:" + port, "[::ffff:127.0.0.1]:" + port, "localhost:" + port, "127.0.0.1", ""} {
		if conn, err := DialPublic(ctx, "tcp", address); err == nil {
			conn.Close()
			t.Errorf("dialed %q", address)
		}
	}
	select {
	case <-accepted:
		t.Fatal("a refused address still reached the local listener")
	case <-time.After(100 * time.Millisecond):
	}
}
