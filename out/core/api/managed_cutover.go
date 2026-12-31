package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"maunium.net/go/mautrix/bridgev2/status"

	"most/core/sources"
)

// managedCutoverState is private to the Android host. Identity tags use a key generated and
// held by that app for this one replacement. The native host never returns the tags over ADB.
// This handler has no MCP, Device Sync, companion, or public network entry point.
type managedCutoverState struct {
	Store            int      `json:"store"`
	Graph            int      `json:"graph"`
	Unsettled        int      `json:"unsettled"`
	InFlight         int      `json:"in_flight"`
	Configured       string   `json:"configured"`
	ConnectedBridges []string `json:"connected_bridges"`
	ConnectedMail    []string `json:"connected_mail"`
	BridgeFaults     []string `json:"bridge_faults"`
	StartupRecovered bool     `json:"startup_recovered"`
}

const (
	cutoverRecoveryPending uint32 = iota
	cutoverRecoveryClean
	cutoverRecoveryInterrupted
)

var errManagedCutoverUnavailable = errors.New("managed update state unavailable")

// AndroidManagedCutoverSnapshot is called only by the native Android host, outside the
// generic Core RPC interface. The caller authenticates the local operator first.
func (c *Core) AndroidManagedCutoverSnapshot(key []byte) ([]byte, error) {
	if !c.cfg.AndroidHost || len(key) != 32 {
		return nil, errManagedCutoverUnavailable
	}
	c.callMu.Lock()
	if c.callsClosed {
		c.callMu.Unlock()
		return nil, errManagedCutoverUnavailable
	}
	c.callWG.Add(1)
	c.callMu.Unlock()
	defer c.callWG.Done()
	ctx, cancel := context.WithTimeout(c.ctx, 2500*time.Millisecond)
	defer cancel()
	state, err := c.sampleManagedCutover(ctx, key)
	if err != nil {
		return nil, errManagedCutoverUnavailable
	}
	return json.Marshal(state)
}

func (c *Core) sampleManagedCutover(ctx context.Context, key []byte) (*managedCutoverState, error) {
	c.mu.Lock()
	ready := c.ready
	for _, h := range c.bridges {
		ready = ready && h.startErr == ""
	}
	c.mu.Unlock()
	recovery := c.managedCutoverRecovery.Load()
	if !ready || c.reads == nil || c.graph == nil || c.keeper == nil || recovery == cutoverRecoveryPending {
		return nil, errManagedCutoverUnavailable
	}
	out := &managedCutoverState{ConnectedBridges: []string{}, ConnectedMail: []string{}, BridgeFaults: []string{},
		StartupRecovered: recovery == cutoverRecoveryInterrupted || c.managedCutoverSendFault.Load()}
	var err error
	out.Store, out.Unsettled, err = c.reads.ManagedCutoverQueue(ctx)
	if err != nil {
		return nil, err
	}
	out.Graph, err = c.graph.StoredSchemaVersion(ctx)
	if err != nil {
		return nil, err
	}
	out.InFlight, err = c.reads.OutboundInFlight(ctx, c.startedAt.UnixMilli())
	if err != nil {
		return nil, err
	}
	accounts, err := c.reads.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	// noteConnected is in process. A CONNECTED state left in SQLite by the previous
	// process cannot make a connector ready after this startup.
	c.dir.mu.Lock()
	connected := make(map[string]bool, len(c.dir.connectedSince))
	for id := range c.dir.connectedSince {
		connected[id] = true
	}
	c.dir.mu.Unlock()
	c.keeper.mu.Lock()
	bridgeStates := make(map[string]string, len(c.keeper.states))
	for id, observed := range c.keeper.states {
		bridgeStates[id] = observed.state
	}
	c.keeper.mu.Unlock()
	var configured []string
	for _, a := range accounts {
		switch {
		case a.Kind == "chat" && a.BridgeID != "" && a.LoginID != "" && !a.LoggedOutLocally():
			tag := managedCutoverTag(key, "bridge", a.BridgeID, a.LoginID, a.ID)
			configured = append(configured, tag)
			if bridgeStates[a.ID] == string(status.StateConnected) && a.State == string(status.StateConnected) {
				out.ConnectedBridges = append(out.ConnectedBridges, tag)
			} else if seen := bridgeStates[a.ID]; seen != "" {
				out.BridgeFaults = append(out.BridgeFaults, managedCutoverTag(key, "bridge-fault", a.ID, seen))
			}
		case isEmailNetwork(a.Network) && a.LoginID != "" && !a.LoggedOutLocally():
			tag := managedCutoverTag(key, "mail", a.Network, a.LoginID, a.ID)
			configured = append(configured, tag)
			if connected[a.ID] && a.State == sources.StateConnected {
				out.ConnectedMail = append(out.ConnectedMail, tag)
			}
		}
	}
	if out.Store <= 0 || out.Graph <= 0 || len(configured) > 256 || len(out.ConnectedBridges) == 0 || len(out.ConnectedMail) == 0 {
		return nil, errManagedCutoverUnavailable
	}
	slices.Sort(configured)
	slices.Sort(out.ConnectedBridges)
	slices.Sort(out.ConnectedMail)
	slices.Sort(out.BridgeFaults)
	out.Configured = managedCutoverTag(key, configured...)
	return out, nil
}

func managedCutoverTag(key []byte, fields ...string) string {
	mac := hmac.New(sha256.New, key)
	// JSON gives the tuple an unambiguous boundary even if an account ID contains punctuation.
	encoded, _ := json.Marshal(fields)
	_, _ = mac.Write(encoded)
	return hex.EncodeToString(mac.Sum(nil))
}
