package devicesync

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestPairedAddressRecoveryRequiresAuthenticatedObservedAndReturnRoutes(t *testing.T) {
	remote := testHistory().open(t)
	wrong := testHistory().open(t)
	remoteInvite, err := remote.Invite("Moving device", testAddress)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wrong.Invite("Other device", testAddress); err != nil {
		t.Fatal(err)
	}

	knownAddress := netip.MustParseAddrPort(remote.Status().Address)
	staleAddress := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.2"), knownAddress.Port())
	record := peerRecord{ID: remoteInvite.Fingerprint, Name: "Moving device", Address: staleAddress.String()}
	projection := testHistory()
	local := projection.open(t)
	if _, err := local.Invite("Home device", testAddress); err != nil {
		t.Fatal(err)
	}

	// Use a quiet local projection to observe the exact admission and recovery
	// transition without depending on the poll goroutine's timing.
	local.mu.Lock()
	state, identity := local.saved, local.identity
	local.mu.Unlock()
	state.Peers = []peerRecord{record}
	var stored []byte
	var saveFails bool
	node := &Node[string]{
		ctx: t.Context(), saved: state, identity: identity, allowLoopback: true,
		peers: make(map[string]*peerState), queued: make(map[string]bool), wake: make(chan struct{}, 1),
		opts: Options[string]{
			Save: func(raw []byte) error {
				if saveFails {
					return errors.New("fixture storage is unavailable")
				}
				stored = raw
				return nil
			},
			Export: func(_ context.Context, after int64, _ int) (Batch[string], error) {
				return Batch[string]{Generation: "fixture", After: after, Cursor: after}, nil
			},
		},
	}
	peer := node.newPeer(record)
	t.Cleanup(peer.cancel)
	node.peers[record.ID] = peer
	request := func(cert *x509.Certificate, address string) int {
		req := httptest.NewRequest(http.MethodPost, historyPath, strings.NewReader(`{"after":0}`))
		req.Header.Set("Content-Type", "application/json")
		req.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}
		req.RemoteAddr = address
		resp := httptest.NewRecorder()
		node.serve(resp, req)
		return resp.Code
	}

	if code := request(wrong.identity.Leaf, knownAddress.String()); code != http.StatusForbidden || peer.observed.fresh() {
		t.Fatalf("unpaired request changed the return route: status=%d, route=%+v", code, peer.observed)
	}
	if code := request(remote.identity.Leaf, "203.0.113.7:12345"); code != http.StatusOK || peer.observed.fresh() {
		t.Fatalf("out-of-scope request address changed the return route: status=%d, route=%+v", code, peer.observed)
	}
	if code := request(remote.identity.Leaf, "127.0.0.1:12345"); code != http.StatusOK || peer.observed.address != knownAddress.String() {
		t.Fatalf("authenticated request did not provide expected route: status=%d, route=%+v", code, peer.observed)
	}
	if updated, tried := node.recoverPeerAddress(peer, identity, record); tried || updated != record {
		t.Fatal("changed a return route before the saved route failed")
	}

	peer.status.Error = peerDisconnected
	observed := peer.observed
	peer.observed.address = wrong.Status().Address
	if updated, tried := node.recoverPeerAddress(peer, identity, record); !tried || updated != record || len(stored) != 0 {
		t.Fatal("changed a return route that presented a different certificate")
	}
	peer.observed = observed
	saveFails = true
	if updated, tried := node.recoverPeerAddress(peer, identity, record); !tried || updated != record || len(stored) != 0 {
		t.Fatal("changed a return route before the updated pairing was saved")
	}
	saveFails = false
	updated, tried := node.recoverPeerAddress(peer, identity, record)
	if !tried || updated.Address != knownAddress.String() || updated.ID != record.ID ||
		updated.Name != record.Name || updated.Purpose != record.Purpose || peer.observed.fresh() {
		t.Fatalf("unexpected recovered route: %+v", updated)
	}
	reloaded, _, err := validateSavedState(stored, false, true)
	if err != nil || len(reloaded.Peers) != 1 || reloaded.Peers[0] != updated {
		t.Fatalf("recovered route did not survive reload: %+v, %v", reloaded.Peers, err)
	}
}

func TestUnreachablePeerChecksBackOffUntilARouteMayBeBack(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := netip.MustParseAddrPort(listener.Addr().String())
	_ = listener.Close()
	cert, seed, err := newIdentity()
	if err != nil {
		t.Fatal(err)
	}
	identity, err := parseIdentity(cert, seed)
	if err != nil {
		t.Fatal(err)
	}
	record := peerRecord{ID: strings.Repeat("a", 64), Name: "Test Desktop", Address: address.String()}
	// A quiet node without its poll goroutine keeps every check explicit.
	node := &Node[string]{
		ctx: t.Context(), identity: identity, allowLoopback: true, server: &http.Server{},
		peers: make(map[string]*peerState), queued: make(map[string]bool), wake: make(chan struct{}, 1),
		opts: Options[string]{LANRendezvous: true, Cursor: func(context.Context, string) (int64, error) { return 0, nil }},
	}
	peer := node.newPeer(record)
	t.Cleanup(peer.cancel)
	node.peers[record.ID] = peer
	// Keep this test on the retry schedule and away from multicast discovery.
	node.rendezvous.cancel = func() {}
	scheduled := func(after time.Duration) bool {
		node.queued = make(map[string]bool)
		node.queueDuePeersLocked(time.Now().Add(after))
		_, queued := node.queued[record.ID]
		return queued
	}

	if !scheduled(0) {
		t.Fatal("a peer without a failure must be checked on every tick")
	}
	for _, minutes := range []time.Duration{1, 2, 4, 8, 10, 10} {
		node.pull(record.ID, false)
		if peer.status.Error != "peer_refused" {
			t.Fatalf("fixture peer status = %q", peer.status.Error)
		}
		if !scheduled(minutes*time.Minute) || minutes > 1 && scheduled((minutes-1)*time.Minute) {
			t.Fatalf("a failing peer should wait %d minutes, retry = %+v", minutes, peer.retry)
		}
	}
	if !scheduled(-time.Hour) {
		t.Fatal("a clock set back must not hold the next check")
	}

	peer.acceptedHistory = true
	for name, contact := range map[string]func(){
		"authenticated request": func() {
			if node.admit(record.ID, "") == nil {
				t.Fatal("paired request was refused")
			}
			peer.active.Done()
		},
		"announcement from the saved address": func() {
			budget := rendezvousBudget{used: make(map[rendezvousAttempt]bool)}
			node.probeRendezvous(t.Context(), rendezvousLink{}, address, &budget)
		},
		"host signal": node.RetryUnreachable,
		"manual sync": func() {
			if err := node.Sync(record.ID); err != nil {
				t.Fatal(err)
			}
		},
	} {
		for range 3 {
			node.pull(record.ID, false)
		}
		if scheduled(0) {
			t.Fatalf("%s: a failing peer was checked without waiting", name)
		}
		contact()
		if !scheduled(0) {
			t.Fatalf("%s did not restore the usual check", name)
		}
	}
}
