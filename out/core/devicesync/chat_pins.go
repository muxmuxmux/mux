package devicesync

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"

	"most/core/pinsync"
)

const chatPinsPath = "/mux-device-sync/v1/chat-pins"
const chatPinsHeader = "Mux-Chat-Pins"

type ChatPinOptions struct {
	Export func(context.Context, string, string) (pinsync.Snapshot, error)
	Apply  func(context.Context, string, string, pinsync.Snapshot) (bool, error)
	Remove func(context.Context, string) error
	Change func()
}

func (n *Node[T]) ChatPinsAuthorized(device, id string) bool {
	if !n.allowed() {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	peer := n.peers[id]
	return !n.closed && n.opts.ChatPins != nil && peer != nil && peer.Purpose == purposeBoth &&
		n.identity.Leaf != nil && fingerprint(n.identity.Leaf) == device
}

func (n *Node[T]) recordChatPinSupport(record peerRecord, supported bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if peer := n.peers[record.ID]; peer != nil && peer.peerRecord == record {
		peer.chatPinSupport = supported
	}
}

func (n *Node[T]) serveChatPins(w http.ResponseWriter, r *http.Request) {
	if n.opts.ChatPins == nil {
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
	var request struct{}
	if err := decodeJSON(r.Body, &request); err != nil {
		http.Error(w, "invalid chat pin request", http.StatusBadRequest)
		return
	}
	n.mu.Lock()
	device := fingerprint(n.identity.Leaf)
	n.mu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	stop := context.AfterFunc(peer.ctx, cancel)
	defer stop()
	snapshot, err := n.opts.ChatPins.Export(ctx, device, id)
	if err == nil {
		data, err := snapshot.Encode()
		if err == nil && ctx.Err() == nil && n.ChatPinsAuthorized(device, id) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(data)
			return
		}
	}
	http.Error(w, "chat pins unavailable", http.StatusServiceUnavailable)
}

func (n *Node[T]) pullChatPins(peer *peerState, identity tls.Certificate, record peerRecord, historyErr error) string {
	if n.opts.ChatPins == nil || record.Purpose != purposeBoth {
		return ""
	}
	if !n.allowed() {
		return "paused"
	}
	if errors.Is(historyErr, ErrUnavailable) || errors.Is(historyErr, ErrUntrusted) {
		return "waiting"
	}
	n.mu.Lock()
	supported := peer.chatPinSupport
	n.mu.Unlock()
	if !supported {
		return "unsupported"
	}
	device := fingerprint(identity.Leaf)
	ctx, cancel := context.WithTimeout(peer.ctx, requestTimeout)
	defer cancel()
	var snapshot pinsync.Snapshot
	if err := n.peerCall(ctx, identity, record, chatPinsPath, struct{}{}, &snapshot, pinsync.MaxBytes); err != nil {
		return "unavailable"
	}
	if ctx.Err() != nil || !n.ChatPinsAuthorized(device, record.ID) {
		return "paused"
	}
	changed, err := n.opts.ChatPins.Apply(ctx, device, record.ID, snapshot)
	if errors.Is(err, pinsync.ErrReset) {
		return "reset"
	}
	if err != nil {
		return "unavailable"
	}
	if changed {
		n.opts.ChatPins.Change()
	}
	return "caught_up"
}
