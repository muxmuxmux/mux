package devicesync

import (
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func TestLANRendezvousUsesOnlyCompleteSameLinkAdvertisements(t *testing.T) {
	link := netip.MustParsePrefix("192.168.2.4/24")
	other := netip.MustParseAddr("192.168.2.5")
	raw, err := rendezvousAnnouncement("mux-synthetic", 27123, other)
	if err != nil {
		t.Fatal(err)
	}
	var message dnsmessage.Message
	if err := message.Unpack(raw); err != nil {
		t.Fatal(err)
	}
	source := netip.AddrPortFrom(other, 5353)
	route, ok := rendezvousAddress(message, other)
	if !rendezvousSource(link, source) || !ok || route != netip.AddrPortFrom(other, 27123) {
		t.Fatalf("valid LAN announcement = %v, %v", route, ok)
	}
	if _, ok := rendezvousAddress(message, netip.MustParseAddr("192.168.2.6")); ok {
		t.Fatal("an advertisement cannot direct a probe to a different device")
	}
	for _, invalid := range []string{"192.168.2.5:5354", "192.168.2.4:5353", "192.168.2.0:5353",
		"192.168.2.255:5353", "192.168.3.5:5353", "100.70.2.5:5353", "203.0.113.1:5353"} {
		if rendezvousSource(link, netip.MustParseAddrPort(invalid)) {
			t.Fatalf("accepted source %s", invalid)
		}
	}
	message.Additionals = message.Additionals[:1]
	if _, ok := rendezvousAddress(message, other); ok {
		t.Fatal("an incomplete announcement cannot direct a probe")
	}
	message.Answers[0].Header.TTL = 0
	if _, ok := rendezvousAddress(message, other); ok {
		t.Fatal("a goodbye cannot direct a probe")
	}
}

func TestLANRendezvousBudgetAndCommonWindow(t *testing.T) {
	clock := time.Unix(0, 0).Add(time.Minute)
	firstStart, firstEnd, round := rendezvousWindowAt(clock.Add(time.Second))
	laterStart, laterEnd, laterRound := rendezvousWindowAt(clock.Add(6 * time.Second))
	next, _, nextRound := rendezvousWindowAt(clock.Add(11 * time.Second))
	if firstStart != clock || firstEnd.Sub(firstStart) != rendezvousWindow ||
		laterStart != firstStart || laterEnd != firstEnd || laterRound != round ||
		next.Sub(firstStart) != rendezvousPeriod || nextRound == round {
		t.Fatal("discovery windows should overlap without remaining active between checks")
	}
	budget := rendezvousBudget{used: make(map[rendezvousAttempt]bool)}
	address := netip.MustParseAddrPort("192.168.2.5:27123")
	for _, peer := range []string{"p1", "p2", "p3", "p4"} {
		attempt := rendezvousAttempt{peer, address}
		if !budget.admit(attempt) || budget.admit(attempt) {
			t.Fatal("duplicate candidate consumed another probe")
		}
	}
	if budget.admit(rendezvousAttempt{"p5", address}) {
		t.Fatal("discovery exceeded the shared probe budget")
	}
}

func TestLANRendezvousRequiresReciprocalTrustBeforePersisting(t *testing.T) {
	localDER, localSeed, err := newIdentity()
	if err != nil {
		t.Fatal(err)
	}
	identity, err := parseIdentity(localDER, localSeed)
	if err != nil {
		t.Fatal(err)
	}
	remoteDER, remoteSeed, err := newIdentity()
	if err != nil {
		t.Fatal(err)
	}
	remoteIdentity, err := parseIdentity(remoteDER, remoteSeed)
	if err != nil {
		t.Fatal(err)
	}
	remote := &Node[string]{ctx: t.Context(), peers: make(map[string]*peerState),
		opts: Options[string]{LANRendezvous: true}}
	server := httptest.NewUnstartedServer(http.HandlerFunc(remote.serve))
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAnyClientCert,
		Certificates: []tls.Certificate{remoteIdentity}}
	server.StartTLS()
	defer server.Close()
	endpoint := netip.MustParseAddrPort(server.Listener.Addr().String())
	known := peerRecord{ID: fingerprint(remoteIdentity.Leaf), Name: "Existing device",
		Address: netip.AddrPortFrom(netip.MustParseAddr("127.0.0.2"), endpoint.Port()).String()}
	state := savedState{Version: protocolVersion, Cert: localDER, Seed: localSeed, Port: 27123, Peers: []peerRecord{known}}

	var stored []byte
	persist := func(raw []byte) error {
		stored = raw
		return nil
	}
	quiet := &Node[string]{
		ctx: t.Context(), saved: state, identity: identity, allowLoopback: true, server: &http.Server{},
		peers: make(map[string]*peerState), queued: make(map[string]bool), wake: make(chan struct{}, 1),
		opts: Options[string]{LANRendezvous: true, Save: func(raw []byte) error { return persist(raw) }},
	}
	peer := quiet.newPeer(known)
	defer peer.cancel()
	peer.status.Error = peerDisconnected
	quiet.peers[known.ID] = peer
	link := rendezvousLink{prefix: netip.MustParsePrefix("127.0.0.1/24")}
	attempt := func() {
		budget := rendezvousBudget{used: make(map[rendezvousAttempt]bool)}
		quiet.probeRendezvous(t.Context(), link, endpoint, &budget)
	}
	attempt()
	if len(stored) != 0 || peer.Address != known.Address {
		t.Fatal("a pinned certificate alone does not prove reciprocal trust")
	}

	// Normal existing pairing supplies reciprocal trust. Discovery never runs
	// an invitation itself or updates the saved grant.
	reciprocal := peerRecord{ID: fingerprint(identity.Leaf), Name: "Test phone", Address: "127.0.0.2:27123"}
	remotePeer := remote.newPeer(reciprocal)
	defer remotePeer.cancel()
	remote.mu.Lock()
	remote.peers[reciprocal.ID] = remotePeer
	remote.mu.Unlock()
	persist = func([]byte) error { return errors.New("fixture storage unavailable") }
	attempt()
	if len(stored) != 0 || peer.Address != known.Address {
		t.Fatal("the committed route must stay unchanged after a persistence error")
	}
	persist = func(raw []byte) error { stored = raw; return nil }
	attempt()
	reloaded, _, err := validateSavedState(stored, false, true)
	if err != nil || len(reloaded.Peers) != 1 || reloaded.Peers[0].ID != known.ID ||
		reloaded.Peers[0].Purpose != known.Purpose || reloaded.Peers[0].Name != known.Name ||
		reloaded.Peers[0].Address != endpoint.String() {
		t.Fatalf("unexpected persisted pairing after address recovery: %+v, %v", reloaded.Peers, err)
	}
}
