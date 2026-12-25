package devicesync

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"

	"most/core/followupsync"
)

const followupsPath = "/mux-device-sync/v1/follow-ups"

type FollowupOptions struct {
	Request  func(context.Context, string, string) (followupsync.Request, error)
	Set      func(context.Context, string, string, string, bool) error
	Export   func(context.Context, string, string, followupsync.Request) (followupsync.Batch, error)
	Apply    func(context.Context, string, string, followupsync.Batch) error
	Defaults *FollowupDefaultOptions
}

func (n *Node[T]) FollowupReviewDevice(ctx context.Context) string {
	if !n.allowed() || n.opts.Followups == nil {
		return ""
	}
	n.mu.Lock()
	if n.closed || n.identity.Leaf == nil {
		n.mu.Unlock()
		return ""
	}
	device := fingerprint(n.identity.Leaf)
	var peers []string
	for id, peer := range n.peers {
		if peer.Purpose == purposeBoth {
			peers = append(peers, id)
		}
	}
	n.mu.Unlock()
	for _, id := range peers {
		if grant, err := n.opts.Followups.Request(ctx, device, id); err == nil && grant.Coordinator == device {
			return device
		}
	}
	return ""
}

func (n *Node[T]) FollowupCoordinator(ctx context.Context, id string) string {
	n.mu.Lock()
	peer := n.peers[id]
	if n.closed || n.opts.Followups == nil || peer == nil || peer.Purpose != purposeBoth || n.identity.Leaf == nil {
		n.mu.Unlock()
		return ""
	}
	device := fingerprint(n.identity.Leaf)
	n.mu.Unlock()
	config, err := n.opts.Followups.Request(ctx, device, id)
	if err != nil {
		return ""
	}
	if config.Coordinator == device {
		return "local"
	}
	return "peer"
}

func (n *Node[T]) SetFollowupSync(id string, local, enabled bool) error {
	if enabled && !n.allowed() {
		return ErrPaused
	}
	n.mu.Lock()
	peer := n.peers[id]
	if n.closed || n.opts.Followups == nil || peer == nil || peer.Purpose != purposeBoth || n.identity.Leaf == nil {
		n.mu.Unlock()
		return ErrPeerNotFound
	}
	device := fingerprint(n.identity.Leaf)
	peer.active.Add(1)
	n.mu.Unlock()
	defer peer.active.Done()
	coordinator := id
	if local {
		coordinator = device
	}
	if err := n.opts.Followups.Set(peer.ctx, device, id, coordinator, enabled); err != nil {
		return err
	}
	n.mu.Lock()
	if n.peers[id] == peer && !n.closed {
		peer.status.FollowupStatus = ""
		if enabled {
			n.queueLocked(id, false)
		}
	}
	n.mu.Unlock()
	n.changed()
	return nil
}

func (n *Node[T]) serveFollowups(w http.ResponseWriter, r *http.Request) {
	if n.opts.Followups == nil {
		http.NotFound(w, r)
		return
	}
	cert := r.TLS.PeerCertificates[0]
	if !currentCertificate(cert) {
		http.Error(w, "device is no longer paired", http.StatusForbidden)
		return
	}
	id := fingerprint(cert)
	peer := n.admit(id, purposeBoth)
	if peer == nil {
		http.Error(w, "device is no longer paired", http.StatusForbidden)
		return
	}
	defer peer.active.Done()
	var query followupsync.Request
	if err := decodeJSON(r.Body, &query); err != nil || !query.Valid() {
		http.Error(w, "invalid Follow-up sync request", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	stop := context.AfterFunc(peer.ctx, cancel)
	defer stop()
	n.mu.Lock()
	device := fingerprint(n.identity.Leaf)
	n.mu.Unlock()
	batch, err := n.opts.Followups.Export(ctx, device, id, query)
	if errors.Is(err, followupsync.ErrDisabled) {
		http.NotFound(w, r)
		return
	}
	if err == nil {
		data, err := batch.Encode()
		if err == nil && n.allowed() && ctx.Err() == nil && peer.ctx.Err() == nil {
			if _, err := n.opts.Followups.Request(ctx, device, id); err == nil {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(data)
				return
			}
		}
	}
	http.Error(w, "Follow-up sync unavailable", http.StatusServiceUnavailable)
}

func (n *Node[T]) pullFollowups(peer *peerState, identity tls.Certificate, record peerRecord, routeUnavailable bool) string {
	if n.opts.Followups == nil || record.Purpose != purposeBoth {
		return ""
	}
	ctx, cancel := context.WithTimeout(peer.ctx, requestTimeout)
	defer cancel()
	if !n.allowed() {
		return "paused"
	}
	device := fingerprint(identity.Leaf)
	query, err := n.opts.Followups.Request(ctx, device, record.ID)
	if errors.Is(err, followupsync.ErrDisabled) {
		if n.opts.Followups.Defaults == nil {
			return ""
		}
		if routeUnavailable {
			return "unavailable"
		}
		if status := n.negotiateFollowupDefault(ctx, peer, identity, record); status != "" {
			return status
		}
		query, err = n.opts.Followups.Request(ctx, device, record.ID)
	}
	if err != nil || !query.Valid() || routeUnavailable {
		return "unavailable"
	}
	if !n.allowed() {
		return "paused"
	}
	var batch followupsync.Batch
	err = n.peerCall(ctx, identity, record, followupsPath, query, &batch, followupsync.MaxPageBytes)
	if (errors.Is(err, followupsync.ErrDisabled) || errors.Is(err, ErrInvalidResponse)) && n.opts.Followups.Defaults != nil {
		if status := n.negotiateFollowupDefault(ctx, peer, identity, record); status != "" {
			return status
		}
		err = n.peerCall(ctx, identity, record, followupsPath, query, &batch, followupsync.MaxPageBytes)
	}
	if errors.Is(err, followupsync.ErrDisabled) {
		return "waiting"
	}
	if err != nil || ctx.Err() != nil || !n.allowed() {
		return "unavailable"
	}
	if batch.Coordinator != query.Coordinator || batch.After != query.Cursor.After ||
		query.Cursor.Generation != "" && batch.Generation != query.Cursor.Generation {
		return "unavailable"
	}
	if err := n.opts.Followups.Apply(ctx, device, record.ID, batch); err != nil {
		return "unavailable"
	}
	if batch.More {
		return "transferring"
	}
	return "caught_up"
}
