package devicesync

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"

	"most/core/contactsync"
)

const contactsPath = "/mux-device-sync/v1/contact-decisions"
const orderedContactsPath = "/mux-device-sync/v2/contact-decisions"

type ContactOptions struct {
	Enabled       func(context.Context, string, string) (bool, error)
	Enable        func(context.Context, string, string) error
	Remove        func(context.Context, string) error
	Export        func(context.Context, string, string) (contactsync.Snapshot, error)
	ExportOrdered func(context.Context, string, string) (contactsync.Snapshot, error)
	Apply         func(context.Context, string, string, contactsync.Snapshot) (bool, error)
	Change        func()
}

func (n *Node[T]) ContactSyncAuthorized(device, id string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	peer := n.peers[id]
	return !n.closed && n.opts.Contacts != nil && peer != nil && peer.Purpose == purposeBoth &&
		n.identity.Leaf != nil && fingerprint(n.identity.Leaf) == device
}

// ensureContacts initializes the snapshot stream only for an admitted combined pairing.
func (n *Node[T]) ensureContacts(ctx context.Context, device, peer string) error {
	if !n.allowed() {
		return ErrPaused
	}
	enabled, err := n.opts.Contacts.Enabled(ctx, device, peer)
	if err != nil || enabled {
		return err
	}
	return n.opts.Contacts.Enable(ctx, device, peer)
}

func (n *Node[T]) serveContacts(w http.ResponseWriter, r *http.Request) {
	if n.opts.Contacts == nil || r.URL.Path == orderedContactsPath && n.opts.Contacts.ExportOrdered == nil {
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
	n.mu.Lock()
	device := fingerprint(n.identity.Leaf)
	n.mu.Unlock()
	if err := n.ensureContacts(ctx, device, id); err != nil {
		http.Error(w, "contact decisions unavailable", http.StatusServiceUnavailable)
		return
	}
	export := n.opts.Contacts.Export
	version := contactsync.Version
	if r.URL.Path == orderedContactsPath {
		export = n.opts.Contacts.ExportOrdered
		version = contactsync.OrderedVersion
	}
	snapshot, err := export(ctx, device, id)
	if err == nil {
		var data []byte
		data, err = snapshot.Encode()
		if err == nil && snapshot.Version == version && n.allowed() && ctx.Err() == nil && peer.ctx.Err() == nil {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(data)
			return
		}
	}
	http.Error(w, "contact decisions unavailable", http.StatusServiceUnavailable)
}

func (n *Node[T]) pullContacts(peer *peerState, identity tls.Certificate, record peerRecord, routeUnavailable bool) string {
	if n.opts.Contacts == nil || record.Purpose != purposeBoth {
		return ""
	}
	if routeUnavailable {
		if !n.allowed() {
			return "paused"
		}
		return "unavailable"
	}
	ctx, cancel := context.WithTimeout(peer.ctx, requestTimeout)
	defer cancel()
	device := fingerprint(identity.Leaf)
	if err := n.ensureContacts(ctx, device, record.ID); err != nil {
		if errors.Is(err, ErrPaused) {
			return "paused"
		}
		return "unavailable"
	}
	var received contactsync.Snapshot
	path, version := contactsPath, contactsync.Version
	if n.opts.Contacts.ExportOrdered != nil {
		path, version = orderedContactsPath, contactsync.OrderedVersion
	}
	err := n.peerCall(ctx, identity, record, path, struct{}{}, &received, contactsync.MaxBytes)
	if path == orderedContactsPath && errors.Is(err, contactsync.ErrDisabled) {
		version = contactsync.Version
		received = contactsync.Snapshot{}
		err = n.peerCall(ctx, identity, record, contactsPath, struct{}{}, &received, contactsync.MaxBytes)
	}
	if errors.Is(err, contactsync.ErrDisabled) {
		return "waiting"
	}
	if err != nil || ctx.Err() != nil || !n.allowed() {
		return "unavailable"
	}
	if _, err := received.Encode(); err != nil || received.Version != version {
		return "unavailable"
	}
	changed, err := n.opts.Contacts.Apply(ctx, device, record.ID, received)
	if errors.Is(err, contactsync.ErrOrderedRequired) {
		return "waiting"
	}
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
