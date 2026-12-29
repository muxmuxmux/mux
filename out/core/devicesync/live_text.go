package devicesync

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"
)

const (
	liveTextPath      = "/mux-device-sync/v1/live-text"
	liveTextHeader    = "Mux-Live-Text"
	liveTextQueueSize = 16
	maxLiveTextBytes  = liveTextQueueSize * (6*8192 + 16384)
	LiveTextLifetime  = 2 * time.Minute
)

// LiveTextRef holds only a local Store row reference while an authenticated route is unavailable.
// ObservedAt records when the source first saw the arrival, independently of its message timestamp.
type LiveTextRef struct {
	ItemID     int64
	ObservedAt int64
	Code       bool
}

type LiveText[T any] struct {
	Generation string `json:"generation"`
	Change     T      `json:"change"`
	ObservedAt int64  `json:"observed_at"`
	Code       bool   `json:"code_eligible,omitempty"`
}

type liveTextRequest[T any] struct {
	Changes []LiveText[T] `json:"changes"`
}

type LiveTextOptions[T any] struct {
	Export  func(context.Context, LiveTextRef) (*LiveText[T], error)
	Receive func(context.Context, string, LiveText[T]) error
}

// QueueLiveText keeps new text out of the serialized history drain. An offline peer retains
// only bounded references in memory. A normal authenticated history request rearms its route.
func (n *Node[T]) QueueLiveText(ref LiveTextRef) {
	if n.liveTextWake == nil || ref.ItemID <= 0 || !n.allowed() {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return
	}
	for _, peer := range n.peers {
		if peer.Purpose != purposeBoth || slices.Contains(peer.liveTexts, ref) {
			continue
		}
		if len(peer.liveTexts) == liveTextQueueSize {
			copy(peer.liveTexts, peer.liveTexts[1:])
			peer.liveTexts = peer.liveTexts[:liveTextQueueSize-1]
		}
		peer.liveTexts = append(peer.liveTexts, ref)
		if peer.liveTextReady {
			n.wakeLiveText()
		}
	}
}

func (n *Node[T]) wakeLiveText() {
	select {
	case n.liveTextWake <- struct{}{}:
	default:
	}
}

func (n *Node[T]) recordLiveTextReady(peer *peerState, address string) {
	if n.liveTextWake == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.closed && n.peers[peer.ID] == peer && peer.Purpose == purposeBoth &&
		(address == "" || peer.Address == address) && !time.Now().Before(peer.liveTextRetry) {
		peer.liveTextReady = true
		if len(peer.liveTexts) != 0 {
			n.wakeLiveText()
		}
	}
}

func (n *Node[T]) runLiveText() {
	defer n.wg.Done()
	for {
		select {
		case <-n.ctx.Done():
			return
		case <-n.liveTextWake:
			n.drainLiveText()
		}
	}
}

func (n *Node[T]) drainLiveText() {
	for n.allowed() {
		n.mu.Lock()
		var next *peerState
		for _, peer := range n.peers {
			if peer.Purpose == purposeBoth && peer.liveTextReady && len(peer.liveTexts) != 0 {
				next = peer
				break
			}
		}
		if next == nil || n.closed {
			n.mu.Unlock()
			return
		}
		refs := slices.Clone(next.liveTexts)
		record, identity := next.peerRecord, n.identity
		next.active.Add(1)
		n.mu.Unlock()

		ctx, cancel := context.WithTimeout(next.ctx, requestTimeout)
		var changes []LiveText[T]
		var err error
		for _, ref := range refs {
			if !LiveTextFresh(ref.ObservedAt, time.Now(), LiveTextLifetime) {
				continue
			}
			var change *LiveText[T]
			change, err = n.opts.LiveText.Export(ctx, ref)
			if err != nil {
				break
			}
			if change != nil {
				changes = append(changes, *change)
			}
		}
		if err == nil && len(changes) != 0 {
			if !n.allowed() || ctx.Err() != nil {
				err = ErrPaused
			} else {
				err = n.peerCall(ctx, identity, record, liveTextPath, liveTextRequest[T]{Changes: changes}, &struct{}{}, 64)
			}
		}
		cancel()
		n.mu.Lock()
		if n.peers[record.ID] == next && next.peerRecord == record {
			if err != nil {
				next.liveTextReady = false
				next.liveTextRetry = time.Now().Add(30 * time.Second)
			} else {
				next.liveTexts = slices.DeleteFunc(next.liveTexts, func(ref LiveTextRef) bool {
					return slices.Contains(refs, ref)
				})
			}
		}
		n.mu.Unlock()
		next.active.Done()
	}
}

// LiveTextFresh admits small clock skew without allowing a future-dated message to linger.
func LiveTextFresh(ts int64, now time.Time, lifetime time.Duration) bool {
	return ts > now.Add(-lifetime).UnixMilli() && ts <= now.Add(5*time.Second).UnixMilli()
}

func (n *Node[T]) LiveTextAuthorized(id string) bool {
	if !n.allowed() {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	peer := n.peers[id]
	return !n.closed && peer != nil && peer.Purpose == purposeBoth
}

func (n *Node[T]) serveLiveText(w http.ResponseWriter, r *http.Request) {
	if n.opts.LiveText == nil || n.opts.LiveText.Receive == nil {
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
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	stop := context.AfterFunc(peer.ctx, cancel)
	defer stop()
	var request liveTextRequest[T]
	if decodeJSON(r.Body, &request) != nil || len(request.Changes) == 0 || len(request.Changes) > liveTextQueueSize {
		http.Error(w, "invalid live text request", http.StatusBadRequest)
		return
	}
	n.observePeerAddress(peer, r.RemoteAddr)
	for _, change := range request.Changes {
		if !n.allowed() || ctx.Err() != nil || peer.ctx.Err() != nil {
			http.Error(w, "live text unavailable", http.StatusServiceUnavailable)
			return
		}
		if LiveTextFresh(change.ObservedAt, time.Now(), LiveTextLifetime) &&
			n.opts.LiveText.Receive(ctx, id, change) != nil {
			http.Error(w, "live text unavailable", http.StatusServiceUnavailable)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct{}{})
}
