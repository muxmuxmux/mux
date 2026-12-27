package devicesync

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
)

const accountHistoryPath = "/mux-device-sync/v1/account-history"

var ErrAccountHistoryUnsupported = errors.New("this paired device does not support account history reconciliation")

type AccountHistoryQuery struct {
	Version    int    `json:"version"`
	Scope      string `json:"scope"`
	Generation string `json:"generation,omitempty"`
	After      int64  `json:"after"`
	PeerAfter  int64  `json:"peer_after"`
}

func (q AccountHistoryQuery) valid() bool {
	if q.Version != 1 || !validFingerprint(q.Scope) || q.PeerAfter < 0 || q.After < q.PeerAfter {
		return false
	}
	if q.Generation == "" {
		return q.After == 0
	}
	generation, err := hex.DecodeString(q.Generation)
	return err == nil && len(generation) == 16 && hex.EncodeToString(generation) == q.Generation
}

type accountHistoryReply[T any] struct {
	Version  int      `json:"version"`
	Progress string   `json:"progress"`
	Batch    Batch[T] `json:"batch"`
}

// PullAccountHistory keeps the exact own-device pairing live through validation and durable apply.
// It transfers one bounded page and never advances the whole-peer cursor.
func (n *Node[T]) PullAccountHistory(ctx context.Context, peerID string,
	prepare func(context.Context, string, string) (AccountHistoryQuery, error),
	apply func(context.Context, AccountHistoryQuery, Batch[T]) error,
) (Batch[T], error) {
	var empty Batch[T]
	if n.opts.AccountHistory == nil || !n.allowed() {
		return empty, ErrPaused
	}
	n.mu.Lock()
	peer := n.peers[peerID]
	if n.closed || peer == nil || peer.Purpose != purposeBoth || n.identity.Leaf == nil {
		n.mu.Unlock()
		return empty, ErrPeerNotFound
	}
	identity, record := n.identity, peer.peerRecord
	peer.active.Add(1)
	n.mu.Unlock()
	defer peer.active.Done()
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	stop := context.AfterFunc(peer.ctx, cancel)
	defer stop()
	query, err := prepare(ctx, fingerprint(identity.Leaf), peerID)
	if err != nil {
		return empty, err
	}
	query.Version = 1
	if !query.valid() {
		return empty, ErrInvalidResponse
	}
	var reply accountHistoryReply[T]
	if err := n.peerCall(ctx, identity, record, accountHistoryPath, query, &reply, maxBatchBytes); err != nil {
		return empty, err
	}
	batch := reply.Batch
	batch.Progress = reply.Progress
	if reply.Version != 1 || !validBatch(batch, query.After) || historyProgress(batch) == "unknown" ||
		(query.Generation != "" && batch.Generation != query.Generation) {
		return empty, ErrInvalidResponse
	}
	if ctx.Err() != nil || peer.ctx.Err() != nil || !n.allowed() {
		return empty, ErrPaused
	}
	if err := apply(ctx, query, batch); err != nil {
		return empty, err
	}
	if n.opts.Batch != nil && len(batch.Changes) != 0 {
		n.opts.Batch(peerID)
	}
	return batch, nil
}

func (n *Node[T]) serveAccountHistory(w http.ResponseWriter, r *http.Request) {
	if n.opts.AccountHistory == nil {
		http.NotFound(w, r)
		return
	}
	cert := r.TLS.PeerCertificates[0]
	if !currentCertificate(cert) {
		http.Error(w, "account history is unavailable", http.StatusForbidden)
		return
	}
	peer := n.admit(fingerprint(cert), purposeBoth)
	if peer == nil {
		http.Error(w, "account history is unavailable", http.StatusForbidden)
		return
	}
	defer peer.active.Done()
	var query AccountHistoryQuery
	if err := decodeJSON(r.Body, &query); err != nil || !query.valid() {
		http.Error(w, "invalid account history request", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	stop := context.AfterFunc(peer.ctx, cancel)
	defer stop()
	n.mu.Lock()
	device := fingerprint(n.identity.Leaf)
	n.mu.Unlock()
	batch, err := n.opts.AccountHistory(ctx, device, peer.ID, query)
	if err != nil || ctx.Err() != nil || peer.ctx.Err() != nil || !n.allowed() || !validBatch(batch, query.After) ||
		historyProgress(batch) == "unknown" {
		http.Error(w, "account history is unavailable", http.StatusServiceUnavailable)
		return
	}
	data, err := json.Marshal(accountHistoryReply[T]{Version: 1, Progress: batch.Progress, Batch: batch})
	if err != nil || len(data) > maxBatchBytes {
		http.Error(w, "account history is unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}
