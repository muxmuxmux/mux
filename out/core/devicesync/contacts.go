package devicesync

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"

	"most/core/contactsync"
)

const contactsPath = "/mux-device-sync/v1/contact-decisions"

type ContactOptions struct {
	Enabled func(context.Context, string, string) (bool, error)
	Set     func(context.Context, string, string, bool) (bool, error)
	Remove  func(context.Context, string) error
	Export  func(context.Context, string, string) (contactsync.Snapshot, error)
	Apply   func(context.Context, string, string, contactsync.Snapshot) (bool, error)
	Change  func()
}

func (n *Node[T]) ContactSyncAuthorized(device, id string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	peer := n.peers[id]
	return !n.closed && n.opts.Contacts != nil && peer != nil && peer.Purpose == purposeBoth &&
		n.identity.Leaf != nil && fingerprint(n.identity.Leaf) == device
}

func (n *Node[T]) SetContactSync(id string, enabled bool) error {
	if enabled && !n.allowed() {
		return ErrPaused
	}
	n.mu.Lock()
	peer := n.peers[id]
	if n.closed || n.opts.Contacts == nil || peer == nil || peer.Purpose != purposeBoth || n.identity.Leaf == nil {
		n.mu.Unlock()
		return ErrPeerNotFound
	}
	device := fingerprint(n.identity.Leaf)
	changed, err := n.opts.Contacts.Set(n.ctx, device, id, enabled)
	if errors.Is(err, contactsync.ErrDisabled) && !enabled {
		err = nil
	}
	if changed {
		peer.status.ContactStatus = ""
		if enabled {
			n.queueLocked(id, false)
		}
	}
	n.mu.Unlock()
	if changed {
		n.opts.Contacts.Change()
		n.changed()
	}
	return err
}

func (n *Node[T]) serveContacts(w http.ResponseWriter, r *http.Request) {
	if n.opts.Contacts == nil {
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
	var query struct{}
	if err := decodeJSON(r.Body, &query); err != nil {
		http.Error(w, "invalid contact decisions request", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	stop := context.AfterFunc(peer.ctx, cancel)
	defer stop()
	// A paired but disabled endpoint behaves like one on earlier software.
	n.mu.Lock()
	device := fingerprint(n.identity.Leaf)
	n.mu.Unlock()
	enabled, err := n.opts.Contacts.Enabled(ctx, device, id)
	if err == nil && !enabled {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "contact decisions unavailable", http.StatusServiceUnavailable)
		return
	}
	snapshot, err := n.opts.Contacts.Export(ctx, device, id)
	if err == nil {
		var data []byte
		data, err = snapshot.Encode()
		if err == nil && n.allowed() && ctx.Err() == nil && peer.ctx.Err() == nil {
			enabled, err = n.opts.Contacts.Enabled(ctx, device, id)
			if err == nil && enabled {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(data)
				return
			}
		}
	}
	http.Error(w, "contact decisions unavailable", http.StatusServiceUnavailable)
}

func (n *Node[T]) pullContacts(peer *peerState, identity tls.Certificate, record peerRecord) string {
	if n.opts.Contacts == nil || record.Purpose != purposeBoth {
		return ""
	}
	ctx, cancel := context.WithTimeout(peer.ctx, requestTimeout)
	defer cancel()
	device := fingerprint(identity.Leaf)
	enabled, err := n.opts.Contacts.Enabled(ctx, device, record.ID)
	if err != nil {
		return "unavailable"
	}
	if !enabled {
		return ""
	}
	if !n.allowed() {
		return "paused"
	}
	var received contactsync.Snapshot
	err = n.peerCall(ctx, identity, record, contactsPath, struct{}{}, &received, contactsync.MaxBytes)
	if errors.Is(err, contactsync.ErrDisabled) {
		return "waiting"
	}
	if err != nil || ctx.Err() != nil || !n.allowed() {
		return "unavailable"
	}
	if _, err := received.Encode(); err != nil {
		return "unavailable"
	}
	changed, err := n.opts.Contacts.Apply(ctx, device, record.ID, received)
	if errors.Is(err, contactsync.ErrReset) {
		return "reset"
	}
	if err != nil {
		return "unavailable"
	}
	if changed {
		n.opts.Contacts.Change()
		n.changed()
	}
	return "caught_up"
}
