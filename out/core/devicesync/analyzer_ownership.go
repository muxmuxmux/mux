package devicesync

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
)

const (
	analyzerOwnershipPath  = "/mux-device-sync/v1/analyzer-ownership"
	analyzerOwnershipLimit = 768 << 10
)

var ErrAnalyzerOwnershipUnsupported = errors.New("this paired device does not support Analyzer ownership")

const (
	AnalyzerOwnerProbe           = "probe"
	AnalyzerOwnerOffer           = "offer"
	AnalyzerOwnerAccept          = "accept"
	AnalyzerOwnerPrepareTransfer = "prepare_transfer"
	AnalyzerOwnerApplyTransfer   = "apply_transfer"
)

type AnalyzerOwnershipRequest struct {
	Version int             `json:"version"`
	Action  string          `json:"action"`
	Scope   string          `json:"scope,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
	Cert    []byte          `json:"certificate,omitempty"`
	Sig     []byte          `json:"signature,omitempty"`
}

type AnalyzerOwnershipReply struct {
	Version int             `json:"version"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type AnalyzerOwnershipOptions struct {
	Handle  func(ctx context.Context, device, peer string, request AnalyzerOwnershipRequest) (json.RawMessage, error)
	Observe func(ctx context.Context, peer string)
}

func (r AnalyzerOwnershipRequest) valid() bool {
	if r.Version != 1 || len(r.Payload) > analyzerOwnershipLimit-4096 {
		return false
	}
	switch r.Action {
	case AnalyzerOwnerProbe:
		return (r.Scope == "" || analyzerOwnerHex(r.Scope)) && len(r.Payload) == 0 && len(r.Cert) == 0 && len(r.Sig) == 0
	case AnalyzerOwnerOffer, AnalyzerOwnerAccept, AnalyzerOwnerPrepareTransfer:
		return analyzerOwnerHex(r.Scope) && json.Valid(r.Payload) && len(r.Cert) == 0 && len(r.Sig) == 0
	case AnalyzerOwnerApplyTransfer:
		return analyzerOwnerHex(r.Scope) && json.Valid(r.Payload) && len(r.Cert) != 0 && len(r.Sig) == ed25519.SignatureSize
	}
	return false
}

func analyzerOwnerHex(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32 && hex.EncodeToString(decoded) == value
}

func (n *Node[T]) AnalyzerOwnershipIdentity(peerID string) (string, error) {
	if n.opts.AnalyzerOwnership == nil || !n.allowed() {
		return "", ErrPaused
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	peer := n.peers[peerID]
	if n.closed || peer == nil || peer.Purpose != purposeBoth || n.identity.Leaf == nil {
		return "", ErrPeerNotFound
	}
	return fingerprint(n.identity.Leaf), nil
}

func (n *Node[T]) CallAnalyzerOwnership(ctx context.Context, peerID string, request AnalyzerOwnershipRequest) (json.RawMessage, error) {
	if n.opts.AnalyzerOwnership == nil || !n.allowed() {
		return nil, ErrPaused
	}
	n.mu.Lock()
	peer := n.peers[peerID]
	if n.closed || peer == nil || peer.Purpose != purposeBoth || n.identity.Leaf == nil {
		n.mu.Unlock()
		return nil, ErrPeerNotFound
	}
	identity, record := n.identity, peer.peerRecord
	peer.active.Add(1)
	n.mu.Unlock()
	defer peer.active.Done()
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	stop := context.AfterFunc(peer.ctx, cancel)
	defer stop()
	request.Version = 1
	if request.Action == AnalyzerOwnerApplyTransfer {
		request.Cert = identity.Leaf.Raw
		request.Sig = ed25519.Sign(identity.PrivateKey.(ed25519.PrivateKey), analyzerTransferSignature(request.Scope, request.Payload))
	}
	if !request.valid() {
		return nil, ErrInvalidResponse
	}
	var reply AnalyzerOwnershipReply
	if err := n.peerCall(ctx, identity, record, analyzerOwnershipPath, request, &reply, analyzerOwnershipLimit); err != nil {
		return nil, err
	}
	if reply.Version != 1 || ctx.Err() != nil || peer.ctx.Err() != nil || !n.allowed() {
		return nil, ErrInvalidResponse
	}
	return reply.Payload, nil
}

func analyzerTransferSignature(scope string, payload []byte) []byte {
	wire, _ := json.Marshal([]any{"mux-analyzer-owner-transfer-v1", scope, json.RawMessage(payload)})
	return wire
}

func (n *Node[T]) serveAnalyzerOwnership(w http.ResponseWriter, r *http.Request) {
	if n.opts.AnalyzerOwnership == nil {
		http.NotFound(w, r)
		return
	}
	cert := r.TLS.PeerCertificates[0]
	peerID := fingerprint(cert)
	if !currentCertificate(cert) {
		http.Error(w, "Analyzer ownership is unavailable", http.StatusForbidden)
		return
	}
	peer := n.admit(peerID, purposeBoth)
	if peer == nil {
		http.Error(w, "Analyzer ownership is unavailable", http.StatusForbidden)
		return
	}
	defer peer.active.Done()
	var request AnalyzerOwnershipRequest
	if err := decodeJSON(r.Body, &request); err != nil || !request.valid() {
		http.Error(w, "invalid Analyzer ownership request", http.StatusBadRequest)
		return
	}
	if request.Action == AnalyzerOwnerApplyTransfer {
		issuer, err := parsePeerCertificate(request.Cert)
		if err != nil || fingerprint(issuer) != peerID ||
			!ed25519.Verify(cert.PublicKey.(ed25519.PublicKey), analyzerTransferSignature(request.Scope, request.Payload), request.Sig) {
			http.Error(w, "invalid Analyzer handoff signature", http.StatusForbidden)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	stop := context.AfterFunc(peer.ctx, cancel)
	defer stop()
	device, err := n.AnalyzerOwnershipIdentity(peerID)
	if err == nil {
		var reply json.RawMessage
		reply, err = n.opts.AnalyzerOwnership.Handle(ctx, device, peerID, request)
		if err == nil && ctx.Err() == nil && n.allowed() {
			data, err := json.Marshal(AnalyzerOwnershipReply{Version: 1, Payload: reply})
			if err == nil && len(data) <= analyzerOwnershipLimit {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(data)
				return
			}
		}
	}
	http.Error(w, "Analyzer ownership is unavailable", http.StatusServiceUnavailable)
}
