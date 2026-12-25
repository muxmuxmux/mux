package devicesync

import (
	"context"
	"crypto/tls"
	"net/netip"
	"time"
)

const (
	peerAddressLifetime = 3 * pollInterval
	maxRetryDelay       = 10 * time.Minute
)

// peerRetry spaces the scheduled checks of a peer whose TCP connection keeps failing to open. It
// holds wall-clock times, because the monotonic clock stops while the device sleeps.
type peerRetry struct {
	delay time.Duration
	at    time.Time
}

func (r *peerRetry) failed(now time.Time) {
	r.delay = min(max(2*r.delay, pollInterval), maxRetryDelay)
	// A failed check ends after the tick that started it. Half an interval of slack keeps the
	// next one on its own tick.
	r.at = now.Round(0).Add(r.delay - pollInterval/2)
}

func (r peerRetry) due(now time.Time) bool {
	wait := r.at.Sub(now.Round(0))
	// A longer wait than any delay means the clock was set back.
	return wait <= 0 || wait > maxRetryDelay
}

func (n *Node[T]) queueDuePeersLocked(now time.Time) {
	for id, peer := range n.peers {
		if peer.retry.due(now) {
			n.queueLocked(id, false)
		}
	}
}

// RetryUnreachable returns every peer to the usual schedule. The host calls it when a route may
// have come back: the user opened the app or the network changed.
func (n *Node[T]) RetryUnreachable() {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, peer := range n.peers {
		peer.retry, peer.attachmentRetry = peerRetry{}, peerRetry{}
	}
}

type observedPeerAddress struct {
	address string
	at      time.Time
}

func (observed observedPeerAddress) fresh() bool {
	return observed.address != "" && time.Since(observed.at) < peerAddressLifetime
}

// Observe the connection's address only after the request passed admission
// using the paired certificate. An older device still listens on its saved port.
func (n *Node[T]) observePeerAddress(peer *peerState, remote string) {
	from, err := netip.ParseAddrPort(remote)
	if err != nil || !validIP(from.Addr(), n.allowLoopback) || !n.allowed() {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed || n.peers[peer.ID] != peer {
		return
	}
	known, err := netip.ParseAddrPort(peer.Address)
	if err != nil {
		return
	}
	candidate := netip.AddrPortFrom(from.Addr().Unmap(), known.Port()).String()
	if candidate == peer.Address {
		return
	}
	changed := candidate != peer.observed.address || !peer.observed.fresh()
	peer.observed = observedPeerAddress{address: candidate, at: time.Now()}
	if changed && !peer.status.Connected {
		n.queueLocked(peer.ID, false)
	}
}

// Verify that the return route presents the same key before changing either the
// saved address or the data route. The TLS probe exchanges no application data.
func (n *Node[T]) recoverPeerAddress(peer *peerState, identity tls.Certificate, record peerRecord) (peerRecord, bool) {
	n.mu.Lock()
	observed := peer.observed
	disconnected := canRetryPeerRoute(peer.status.Error)
	n.mu.Unlock()
	if !disconnected || !observed.fresh() || !n.allowed() {
		return record, false
	}

	ctx, cancel := context.WithTimeout(peer.ctx, 3*time.Second)
	defer cancel()
	dialer := tls.Dialer{Config: pinnedPeerTLS(identity, record.ID)}
	connection, err := dialer.DialContext(ctx, "tcp", observed.address)
	if err != nil {
		return record, true
	}
	_ = connection.Close()

	n.mu.Lock()
	defer n.mu.Unlock()
	if peer.observed.address != observed.address {
		return record, true
	}
	updated, _ := n.saveRecoveredAddressLocked(peer, record, observed.address)
	return updated, true
}

func (n *Node[T]) saveRecoveredAddressLocked(peer *peerState, record peerRecord, address string) (peerRecord, bool) {
	if n.closed || n.peers[record.ID] != peer || peer.peerRecord != record ||
		peer.ctx.Err() != nil || !n.allowed() {
		return record, false
	}
	updated := record
	updated.Address = address
	next := n.saved
	next.Peers = append([]peerRecord(nil), n.saved.Peers...)
	for i := range next.Peers {
		if next.Peers[i].ID != record.ID {
			continue
		}
		next.Peers[i] = updated
		if err := n.saveLocked(next); err != nil {
			return record, false
		}
		peer.peerRecord = updated
		peer.status.Address = updated.Address
		peer.observed = observedPeerAddress{}
		return updated, true
	}
	return record, false
}
