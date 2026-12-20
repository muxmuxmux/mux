package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"

	"maunium.net/go/mautrix/bridgev2"

	"most/core/devicesync"
	"most/core/localmx"
	"most/core/store"
)

type analyzerOwnerOffer struct {
	Scope   string `json:"scope"`
	Network string `json:"network"`
	Proof   string `json:"proof"`
}

type analyzerOwnerWitness struct {
	Scope string `json:"scope"`
	Owner string `json:"owner"`
	Epoch int64  `json:"epoch"`
}

type analyzerOwnerProbe struct {
	Available bool                  `json:"available"`
	Offers    []analyzerOwnerOffer  `json:"offers,omitempty"`
	Witness   *analyzerOwnerWitness `json:"witness,omitempty"`
}

type analyzerOwnerAccountRow struct {
	Account string `json:"account_id"`
	Name    string `json:"name"`
	Network string `json:"network"`
	Status  string `json:"status"`
	Offer   string `json:"offer,omitempty"`
	Epoch   int64  `json:"epoch,omitempty"`
}

type analyzerOwnerView struct {
	Available     bool                      `json:"available"`
	PeerAvailable bool                      `json:"peer_available"`
	Reachable     bool                      `json:"reachable"`
	Accounts      []analyzerOwnerAccountRow `json:"accounts"`
}

func decodeAnalyzerOwnerPayload[T any](raw []byte) (T, error) {
	var value T
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil || decoder.Decode(new(any)) != io.EOF {
		return value, devicesync.ErrInvalidResponse
	}
	return value, nil
}

func analyzerAccountProof(scope string, account *store.Account) string {
	key, err := hex.DecodeString(scope)
	if err != nil || len(key) != 32 || hex.EncodeToString(key) != scope {
		return ""
	}
	data, _ := json.Marshal([]string{"analyzer-account-v1", account.Network, account.LoginID})
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(data)
	return hex.EncodeToString(mac.Sum(nil))
}

func (c *Core) analyzerOwnerReady() bool {
	if c.cfg.AnalyzerOwnershipDir == "" || c.receiptPolicy().Incognito {
		return false
	}
	route, reason := c.analyzerProviderReason(c.ctx, store.GlobalProfile)
	if reason != "eligible" {
		return false
	}
	if route.local() {
		return false
	}
	_, err := c.muxAIEndpoint(route.account)
	return err == nil
}

func (c *Core) analyzerOwnerAccount(account *store.Account) bool {
	if !store.AnalyzerSharedAccount(account) || account.State != "CONNECTED" {
		return false
	}
	login, err := c.cachedBridgeLogin(account)
	return err == nil && analyzerOwnerAuthenticatedLogin(account, login)
}

func analyzerOwnerAuthenticatedLogin(account *store.Account, login *bridgev2.UserLogin) bool {
	if login == nil || login.UserLogin == nil || login.UserMXID != localmx.OwnerMXID || string(login.ID) != account.LoginID || login.Client == nil {
		return false
	}
	if account.Network == "discord" {
		return string(login.BridgeID) == account.Network && analyzerOwnerDiscordPrincipalMatches(login)
	}
	return login.Client.IsLoggedIn()
}

func (c *Core) serveAnalyzerOwner(ctx context.Context, device, peer string, req devicesync.AnalyzerOwnershipRequest) (json.RawMessage, error) {
	if c.cfg.AnalyzerOwnershipDir == "" || c.receiptPolicy().Incognito {
		return nil, devicesync.ErrPaused
	}
	if req.Action == devicesync.AnalyzerOwnerAccept || req.Action == devicesync.AnalyzerOwnerApplyTransfer {
		defer c.publish(map[string]any{"type": "devicesync.changed"})
	}
	c.analyzerOwnerMu.Lock()
	defer c.analyzerOwnerMu.Unlock()
	if req.Action == devicesync.AnalyzerOwnerProbe {
		return c.serveAnalyzerOwnerProbe(ctx, device, peer, req.Scope)
	}
	if req.Action != devicesync.AnalyzerOwnerApplyTransfer {
		if _, err := c.activeAnalyzerProfile(ctx, store.GlobalProfile); err != nil {
			return nil, err
		}
	}
	if req.Action == devicesync.AnalyzerOwnerOffer {
		return c.checkAnalyzerOwnerOffer(ctx, peer, req)
	}
	for accountID, anchor := range c.analyzerOwnerAnchors {
		b := anchor.Binding
		if b.ScopeID != req.Scope || b.LocalPin != device || b.PeerPin != peer {
			continue
		}
		switch req.Action {
		case devicesync.AnalyzerOwnerAccept:
			return c.activateAnalyzerOwnerOffer(ctx, anchor, req.Payload)
		case devicesync.AnalyzerOwnerPrepareTransfer, devicesync.AnalyzerOwnerApplyTransfer:
			return c.serveAnalyzerOwnerTransfer(ctx, accountID, anchor, req)
		}
	}
	return nil, store.ErrAnalyzerOwnershipScope
}

func (c *Core) checkAnalyzerOwnerOffer(ctx context.Context, peer string, req devicesync.AnalyzerOwnershipRequest) (json.RawMessage, error) {
	offer, err := decodeAnalyzerOwnerPayload[analyzerOwnerOffer](req.Payload)
	if err != nil || offer.Scope != req.Scope || offer.Proof == "" {
		return nil, store.ErrAnalyzerOwnershipScope
	}
	accounts, err := c.reads.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	for _, account := range accounts {
		if account.Network != offer.Network || !c.analyzerOwnerAccount(account) ||
			!hmac.Equal([]byte(offer.Proof), []byte(analyzerAccountProof(offer.Scope, account))) {
			continue
		}
		if _, err := c.Store.AnalyzerOwnerStatus(ctx, account.ID); !errors.Is(err, sql.ErrNoRows) {
			return nil, store.ErrAnalyzerOwnershipFence
		}
		return json.Marshal(analyzerOwnerWitness{Scope: offer.Scope, Owner: peer, Epoch: 1})
	}
	return nil, store.ErrAnalyzerOwnershipScope
}

func (c *Core) serveAnalyzerOwnerProbe(ctx context.Context, device, peer, scope string) (json.RawMessage, error) {
	probe := analyzerOwnerProbe{Available: c.analyzerOwnerReady()}
	for id, anchor := range c.analyzerOwnerAnchors {
		b := anchor.Binding
		if b.LocalPin != device || b.PeerPin != peer || (scope != "" && b.ScopeID != scope) {
			continue
		}
		status, err := c.Store.AnalyzerOwnerStatus(ctx, id)
		if err != nil || status.Binding != b || status.Phase != anchor.Phase {
			continue
		}
		if scope != "" {
			probe.Witness = &analyzerOwnerWitness{Scope: b.ScopeID, Owner: b.OwnerPin, Epoch: b.Epoch}
			break
		}
		if probe.Available && (anchor.Phase == "staged" || anchor.Phase == "active") && b.OwnerPin == device && b.Epoch == 1 {
			account, err := c.reads.GetAccount(ctx, id)
			if err == nil && c.analyzerOwnerAccount(account) && len(probe.Offers) < 16 {
				probe.Offers = append(probe.Offers, analyzerOwnerOffer{Scope: b.ScopeID, Network: account.Network, Proof: analyzerAccountProof(b.ScopeID, account)})
			}
		}
	}
	return json.Marshal(probe)
}

func (c *Core) activateAnalyzerOwnerOffer(ctx context.Context, anchor analyzerOwnerAnchor, payload json.RawMessage) (json.RawMessage, error) {
	b := anchor.Binding
	if !c.analyzerOwnerReady() || b.OwnerPin != b.LocalPin || b.Epoch != 1 || (anchor.Phase != "staged" && anchor.Phase != "active") {
		return nil, store.ErrAnalyzerOwnershipFence
	}
	offer, err := decodeAnalyzerOwnerPayload[analyzerOwnerOffer](payload)
	account, accountErr := c.reads.GetAccount(ctx, b.AccountID)
	if err != nil || accountErr != nil || !c.analyzerOwnerAccount(account) || offer.Scope != b.ScopeID ||
		offer.Network != account.Network || !hmac.Equal([]byte(offer.Proof), []byte(analyzerAccountProof(b.ScopeID, account))) {
		return nil, store.ErrAnalyzerOwnershipScope
	}
	anchor.Phase = "active"
	if err := c.setAnalyzerOwnerAnchor(anchor); err != nil {
		return nil, err
	}
	fence := store.AnalyzerOwnerFence{ScopeID: b.ScopeID, FencedPin: b.PeerPin, NextOwnerPin: b.LocalPin, Epoch: 1}
	if err := c.Store.ActivateInitialAnalyzerOwner(ctx, b, fence, c.now().UnixMilli()); err != nil {
		return nil, err
	}
	c.wakeReminderLoop()
	return json.Marshal(analyzerOwnerWitness{Scope: b.ScopeID, Owner: b.LocalPin, Epoch: 1})
}

func (c *Core) probeAnalyzerOwner(ctx context.Context, peer, scope string) (analyzerOwnerProbe, error) {
	raw, err := c.deviceSync.CallAnalyzerOwnership(ctx, peer, devicesync.AnalyzerOwnershipRequest{Action: devicesync.AnalyzerOwnerProbe, Scope: scope})
	if err != nil {
		return analyzerOwnerProbe{}, err
	}
	probe, err := decodeAnalyzerOwnerPayload[analyzerOwnerProbe](raw)
	if err != nil || len(probe.Offers) > 16 {
		return analyzerOwnerProbe{}, devicesync.ErrInvalidResponse
	}
	return probe, nil
}

func (c *Core) handleAnalyzerOwner(method string, raw json.RawMessage) (any, error) {
	p, err := decodeAnalyzerOwnerPayload[struct {
		Peer    string `json:"peer_id"`
		Account string `json:"account_id,omitempty"`
		Scope   string `json:"scope,omitempty"`
	}](raw)
	if err != nil || c.cfg.AnalyzerOwnershipDir == "" || c.receiptPolicy().Incognito {
		return nil, store.ErrAnalyzerOwnershipScope
	}
	ctx := c.ctx
	device, err := c.deviceSync.AnalyzerOwnershipIdentity(p.Peer)
	if err != nil {
		return nil, err
	}
	if _, err := c.activeAnalyzerProfile(ctx, store.GlobalProfile); err != nil {
		return nil, err
	}
	if method == "devicesync.analyzer_owner_status" {
		return c.analyzerOwnerView(ctx, device, p.Peer)
	}
	account, err := c.reads.GetAccount(ctx, p.Account)
	if err != nil || !c.analyzerOwnerAccount(account) {
		return nil, store.ErrAnalyzerOwnershipScope
	}
	defer c.publish(map[string]any{"type": "devicesync.changed"})
	switch method {
	case "devicesync.analyzer_owner_offer":
		return map[string]bool{"ok": true}, c.beginAnalyzerOwnerOffer(ctx, account, device, p.Peer)
	case "devicesync.analyzer_owner_accept":
		return map[string]bool{"ok": true}, c.acceptAnalyzerOwner(ctx, account, device, p.Peer, p.Scope)
	case "devicesync.analyzer_owner_prepare_transfer":
		return map[string]bool{"ok": true}, c.prepareToAcceptAnalyzerOwner(ctx, account.ID, device, p.Peer)
	case "devicesync.analyzer_owner_transfer":
		return map[string]bool{"ok": true}, c.transferAnalyzerOwner(ctx, account.ID, device, p.Peer)
	}
	return nil, store.ErrAnalyzerOwnershipScope
}

// deviceSyncBackgroundProcessing reads only local ownership. The regular sync loop verifies owners.
func (c *Core) deviceSyncBackgroundProcessing(peer devicesync.Peer) string {
	if c.cfg.AnalyzerOwnershipDir == "" {
		return "not_offloaded"
	}
	if c.receiptPolicy().Incognito {
		return "paused"
	}
	device, err := c.deviceSync.AnalyzerOwnershipIdentity(peer.ID)
	if err != nil {
		return "unavailable"
	}
	c.analyzerOwnerMu.Lock()
	var anchors []analyzerOwnerAnchor
	for _, anchor := range c.analyzerOwnerAnchors {
		if anchor.Binding.LocalPin == device && anchor.Binding.PeerPin == peer.ID {
			anchors = append(anchors, anchor)
		}
	}
	c.analyzerOwnerMu.Unlock()
	if len(anchors) == 0 {
		return "not_offloaded"
	}
	if _, err := c.activeAnalyzerProfile(c.ctx, store.GlobalProfile); err != nil {
		return "paused"
	}
	var local, remote, waiting bool
	for _, anchor := range anchors {
		binding := anchor.Binding
		status, err := c.reads.AnalyzerOwnerStatus(c.ctx, binding.AccountID)
		switch {
		case err != nil || status.Binding != binding || status.Phase != anchor.Phase ||
			status.Checkpoint < anchor.Checkpoint || anchor.AwaitingAck:
			waiting = true
		case binding.OwnerPin == device && anchor.Phase == "active" && status.Verified:
			local = true
		case binding.OwnerPin == peer.ID && (anchor.Phase == "fenced" || anchor.Phase == "staged" && anchor.Accepted):
			remote = true
		default:
			waiting = true
		}
	}
	switch {
	case remote && !peer.Connected:
		return "offloaded_disconnected"
	case remote && (local || waiting):
		return "some_offloaded"
	case remote:
		return "offloaded"
	case waiting:
		return "waiting_verification"
	default:
		return "on_device"
	}
}

func (c *Core) beginAnalyzerOwnerOffer(ctx context.Context, account *store.Account, device, peer string) error {
	if !c.analyzerOwnerReady() {
		return store.ErrAnalyzerOwnershipScope
	}
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	binding := store.AnalyzerOwnerBinding{AccountID: account.ID, ScopeID: hex.EncodeToString(nonce[:]),
		LocalPin: device, PeerPin: peer, OwnerPin: device, Epoch: 1}
	c.analyzerOwnerMu.Lock()
	prior, found := c.analyzerOwnerAnchors[account.ID]
	c.analyzerOwnerMu.Unlock()
	if found {
		if prior.Phase == "staged" && prior.Binding.LocalPin == device && prior.Binding.PeerPin == peer && prior.Binding.OwnerPin == device {
			return nil
		}
		return store.ErrAnalyzerOwnershipFence
	}
	offer := analyzerOwnerOffer{Scope: binding.ScopeID, Network: account.Network, Proof: analyzerAccountProof(binding.ScopeID, account)}
	payload, _ := json.Marshal(offer)
	signedPeer, err := c.deviceSync.CallAnalyzerOwnership(ctx, peer, devicesync.AnalyzerOwnershipRequest{
		Action: devicesync.AnalyzerOwnerOffer, Scope: offer.Scope, Payload: payload,
	})
	if err != nil {
		return err
	}
	match, err := decodeAnalyzerOwnerPayload[analyzerOwnerWitness](signedPeer)
	if err != nil || match != (analyzerOwnerWitness{Scope: offer.Scope, Owner: device, Epoch: 1}) {
		return store.ErrAnalyzerOwnershipScope
	}
	c.analyzerOwnerMu.Lock()
	defer c.analyzerOwnerMu.Unlock()
	if _, exists := c.analyzerOwnerAnchors[account.ID]; exists {
		return store.ErrAnalyzerOwnershipFence
	}
	return c.stageAnalyzerOwner(ctx, binding, true)
}

func (c *Core) stageAnalyzerOwner(ctx context.Context, binding store.AnalyzerOwnerBinding, recoverOffer bool) error {
	// Start and drain use the same admission lock. A custom-profile opportunity or a
	// cancelled native ticket must also finish before this first account fence is attested.
	c.callMu.Lock()
	defer c.callMu.Unlock()
	if c.callsClosed || c.analyzerWorking.Load() != nil || !c.nativeAnalyzer.Idle() {
		return errAnalyzerOwnerDraining
	}
	if status, err := c.Store.AnalyzerOwnerStatus(ctx, binding.AccountID); err == nil && status.Phase == "staged" && recoverOffer &&
		status.Binding.LocalPin == binding.LocalPin && status.Binding.PeerPin == binding.PeerPin && status.Binding.OwnerPin == binding.OwnerPin {
		binding = status.Binding
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err := c.Store.StageAnalyzerOwner(ctx, binding, c.now().UnixMilli()); err != nil {
		return err
	}
	return c.setAnalyzerOwnerAnchor(analyzerOwnerAnchor{Binding: binding, Phase: "staged"})
}

func (c *Core) acceptAnalyzerOwner(ctx context.Context, account *store.Account, device, peer, scope string) error {
	probe, err := c.probeAnalyzerOwner(ctx, peer, "")
	if err != nil || !probe.Available {
		return store.ErrAnalyzerOwnershipFence
	}
	var exact analyzerOwnerOffer
	for _, offer := range probe.Offers {
		if offer.Scope == scope && offer.Proof != "" && offer.Network == account.Network && hmac.Equal([]byte(offer.Proof), []byte(analyzerAccountProof(scope, account))) {
			exact = offer
			break
		}
	}
	if exact.Proof == "" {
		return store.ErrAnalyzerOwnershipScope
	}
	b := store.AnalyzerOwnerBinding{AccountID: account.ID, ScopeID: scope, LocalPin: device, PeerPin: peer, OwnerPin: peer, Epoch: 1}
	c.analyzerOwnerMu.Lock()
	err = c.stageAnalyzerOwner(ctx, b, false)
	c.analyzerOwnerMu.Unlock()
	if err != nil {
		return err
	}
	payload, _ := json.Marshal(exact)
	raw, err := c.deviceSync.CallAnalyzerOwnership(ctx, peer, devicesync.AnalyzerOwnershipRequest{
		Action: devicesync.AnalyzerOwnerAccept, Scope: scope, Payload: payload,
	})
	if err != nil {
		return err
	}
	witness, err := decodeAnalyzerOwnerPayload[analyzerOwnerWitness](raw)
	if err != nil || witness != (analyzerOwnerWitness{Scope: scope, Owner: peer, Epoch: 1}) {
		return devicesync.ErrInvalidResponse
	}
	c.analyzerOwnerMu.Lock()
	defer c.analyzerOwnerMu.Unlock()
	anchor := c.analyzerOwnerAnchors[account.ID]
	if anchor.Binding != b || anchor.Phase != "staged" {
		return store.ErrAnalyzerOwnershipFence
	}
	anchor.Accepted = true
	return c.setAnalyzerOwnerAnchor(anchor)
}

func (c *Core) analyzerOwnerView(ctx context.Context, device, peer string) (analyzerOwnerView, error) {
	probe, probeErr := c.probeAnalyzerOwner(ctx, peer, "")
	result := analyzerOwnerView{Available: c.analyzerOwnerReady(), PeerAvailable: probe.Available, Reachable: probeErr == nil,
		Accounts: []analyzerOwnerAccountRow{}}
	accounts, err := c.reads.ListAccounts(ctx)
	if err != nil {
		return result, err
	}
	c.analyzerOwnerMu.Lock()
	defer c.analyzerOwnerMu.Unlock()
	for _, account := range accounts {
		if !store.AnalyzerSharedAccount(account) {
			continue
		}
		row := analyzerOwnerAccountRow{Account: account.ID, Name: account.RemoteName, Network: account.Network, Status: "unshared"}
		anchor, exists := c.analyzerOwnerAnchors[account.ID]
		if exists {
			b := anchor.Binding
			if b.LocalPin != device || b.PeerPin != peer {
				continue
			}
			row.Epoch = b.Epoch
			status, err := c.Store.AnalyzerOwnerStatus(ctx, account.ID)
			switch {
			case anchor.Phase == "draining" || anchor.AwaitingAck:
				row.Status = "handoff_pending"
			case err != nil || status.Binding != b || status.Phase != anchor.Phase:
				row.Status = "fenced"
			case anchor.Phase == "staged" && b.OwnerPin == device:
				row.Status = "waiting_acceptance"
			case anchor.Phase == "active" && status.Verified && b.OwnerPin == device:
				row.Status = "owned_here"
			case anchor.Phase == "active" && b.OwnerPin == device:
				row.Status = "waiting_verification"
			case b.OwnerPin == peer && !result.Reachable:
				row.Status = "owner_offline"
			case anchor.ReadyEpoch > b.Epoch:
				row.Status = "ready_for_handoff"
			default:
				row.Status = "owned_by_peer"
			}
		}
		if (!exists || (!anchor.Accepted && row.Status == "owned_by_peer")) && c.analyzerOwnerAccount(account) {
			for _, offer := range probe.Offers {
				if offer.Network == account.Network && offer.Proof != "" && hmac.Equal([]byte(offer.Proof), []byte(analyzerAccountProof(offer.Scope, account))) {
					row.Offer, row.Status = offer.Scope, "accept_offer"
					break
				}
			}
		}
		if exists || row.Offer != "" || c.analyzerOwnerAccount(account) {
			result.Accounts = append(result.Accounts, row)
		}
	}
	return result, nil
}
