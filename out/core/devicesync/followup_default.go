package devicesync

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"

	"most/core/followupsync"
)

const followupDefaultPath = "/mux-device-sync/v1/follow-up-default"

type FollowupDefaultOptions struct {
	State       func(context.Context, string, string) (coordinator string, enabled, disabled bool, err error)
	Enable      func(context.Context, string, string, string) error
	NativeReady func() bool
}

type followupDefaultQuery struct {
	Version     int    `json:"version"`
	Coordinator string `json:"coordinator,omitempty"`
}

type followupDefaultPolicy struct {
	Version     int    `json:"version"`
	Coordinator string `json:"coordinator,omitempty"`
	Enabled     bool   `json:"enabled"`
	Disabled    bool   `json:"disabled"`
	NativeReady bool   `json:"native_ready"`
}

func (p followupDefaultPolicy) valid(device, peer string) bool {
	return p.Version == 1 && (!p.Enabled && p.Coordinator == "" || !p.Disabled && (p.Coordinator == device || p.Coordinator == peer))
}

func (o FollowupDefaultOptions) policy(ctx context.Context, device, peer string) (followupDefaultPolicy, error) {
	coordinator, enabled, disabled, err := o.State(ctx, device, peer)
	return followupDefaultPolicy{Version: 1, Coordinator: coordinator, Enabled: enabled, Disabled: disabled, NativeReady: o.NativeReady()}, err
}

func (n *Node[T]) serveFollowupDefault(w http.ResponseWriter, r *http.Request) {
	if n.opts.Followups == nil || n.opts.Followups.Defaults == nil {
		http.NotFound(w, r)
		return
	}
	cert := r.TLS.PeerCertificates[0]
	id := fingerprint(cert)
	if !currentCertificate(cert) {
		http.Error(w, "device is no longer paired", http.StatusForbidden)
		return
	}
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
	var query followupDefaultQuery
	if err := decodeJSON(r.Body, &query); err != nil || query.Version != 1 {
		http.Error(w, "invalid Follow-up request", http.StatusBadRequest)
		return
	}
	n.mu.Lock()
	device := fingerprint(n.identity.Leaf)
	n.mu.Unlock()
	if query.Coordinator != "" && query.Coordinator != id && query.Coordinator != device {
		http.Error(w, "invalid Follow-up coordinator", http.StatusBadRequest)
		return
	}
	opts := n.opts.Followups.Defaults
	policy, err := opts.policy(ctx, device, id)
	if err != nil || !policy.valid(device, id) || !n.allowed() || ctx.Err() != nil {
		http.Error(w, "Follow-up sync unavailable", http.StatusServiceUnavailable)
		return
	}
	if !policy.Disabled && query.Coordinator != "" {
		if policy.Coordinator != "" && policy.Coordinator != query.Coordinator || policy.Coordinator == "" && id > device {
			http.Error(w, "Follow-up coordinator disagrees", http.StatusConflict)
			return
		}
		if err := opts.Enable(ctx, device, id, query.Coordinator); err != nil {
			http.Error(w, "Follow-up sync unavailable", http.StatusServiceUnavailable)
			return
		}
		policy.Coordinator, policy.Enabled = query.Coordinator, true
	}
	if !n.allowed() || ctx.Err() != nil {
		http.Error(w, "Follow-up sync unavailable", http.StatusServiceUnavailable)
		return
	}
	if !policy.Disabled && (query.Coordinator != "" || policy.Coordinator == "" && device < id) {
		n.mu.Lock()
		if n.peers[id] == peer && !n.closed {
			n.queueLocked(id, false)
		}
		n.mu.Unlock()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(policy)
}

// Empty status means the two compatible endpoints have the same admitted role. The original
// Follow-up cursor, opted-in history, and transfer wire are independent of role negotiation.
func (n *Node[T]) negotiateFollowupDefault(ctx context.Context, peer *peerState, identity tls.Certificate, record peerRecord) string {
	device, other := fingerprint(identity.Leaf), record.ID
	opts := n.opts.Followups.Defaults
	local, err := opts.policy(ctx, device, other)
	if err != nil || !local.valid(device, other) || !n.allowed() {
		return "unavailable"
	}
	if local.Disabled {
		return "disabled"
	}
	var remote followupDefaultPolicy
	if err := n.peerCall(ctx, identity, record, followupDefaultPath, followupDefaultQuery{Version: 1}, &remote, 4096); err != nil {
		if errors.Is(err, followupsync.ErrDisabled) {
			if local.Coordinator != "" {
				return "waiting"
			}
			return "unsupported"
		}
		return "unavailable"
	}
	if !remote.valid(device, other) || ctx.Err() != nil || peer.ctx.Err() != nil || !n.allowed() {
		return "unavailable"
	}
	if remote.Disabled {
		return "disabled"
	}
	if local.Coordinator != "" && remote.Coordinator != "" && local.Coordinator != remote.Coordinator {
		return "coordinator_conflict"
	}
	chosen := local.Coordinator
	if chosen == "" {
		chosen = remote.Coordinator
	}
	if chosen == "" {
		// Only one cert pin can propose when neither side has committed a choice; native
		// readiness may change on later probes, but a saved role always takes precedence.
		if device > other {
			return "waiting"
		}
		chosen = device
		if remote.NativeReady && !local.NativeReady {
			chosen = other
		}
	}
	if err := opts.Enable(ctx, device, other, chosen); err != nil {
		return "unavailable"
	}
	if !remote.Enabled {
		if remote.Coordinator == "" && device > other {
			return "waiting"
		}
		var accepted followupDefaultPolicy
		err := n.peerCall(ctx, identity, record, followupDefaultPath, followupDefaultQuery{Version: 1, Coordinator: chosen}, &accepted, 4096)
		if err != nil || !accepted.valid(device, other) || accepted.Coordinator != chosen || !accepted.Enabled || ctx.Err() != nil || !n.allowed() {
			return "unavailable"
		}
	}
	return ""
}
