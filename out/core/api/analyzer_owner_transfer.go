package api

import (
	"context"
	"encoding/json"
	"errors"

	"most/core/devicesync"
	"most/core/store"
)

var errAnalyzerOwnerDraining = errors.New("Waiting for the current Analyzer work to finish before transfer.")

func (c *Core) prepareToAcceptAnalyzerOwner(ctx context.Context, account, device, peer string) error {
	if !c.analyzerOwnerReady() {
		return store.ErrAnalyzerOwnershipFence
	}
	c.analyzerOwnerMu.Lock()
	defer c.analyzerOwnerMu.Unlock()
	anchor, found := c.analyzerOwnerAnchors[account]
	b := anchor.Binding
	if !found || b.LocalPin != device || b.PeerPin != peer || b.OwnerPin != peer || anchor.AwaitingAck ||
		(anchor.Phase != "staged" && anchor.Phase != "fenced") {
		return store.ErrAnalyzerOwnershipFence
	}
	status, err := c.Store.AnalyzerOwnerStatus(ctx, account)
	if err != nil || status.Binding != b || status.Phase != anchor.Phase {
		return store.ErrAnalyzerOwnershipFence
	}
	anchor.ReadyEpoch = b.Epoch + 1
	return c.setAnalyzerOwnerAnchor(anchor)
}

func (c *Core) serveAnalyzerOwnerTransfer(ctx context.Context, account string, anchor analyzerOwnerAnchor, req devicesync.AnalyzerOwnershipRequest) (json.RawMessage, error) {
	b := anchor.Binding
	if req.Action == devicesync.AnalyzerOwnerPrepareTransfer {
		if !c.analyzerOwnerReady() {
			return nil, store.ErrAnalyzerOwnershipFence
		}
		proposed, err := decodeAnalyzerOwnerPayload[analyzerOwnerWitness](req.Payload)
		if err != nil || b.OwnerPin != b.PeerPin || proposed != (analyzerOwnerWitness{Scope: b.ScopeID, Owner: b.LocalPin, Epoch: b.Epoch + 1}) ||
			anchor.ReadyEpoch != proposed.Epoch || (anchor.Phase != "staged" && anchor.Phase != "fenced") {
			return nil, store.ErrAnalyzerOwnershipFence
		}
		return json.Marshal(proposed)
	}
	handoff, err := decodeAnalyzerOwnerPayload[store.AnalyzerOwnerHandoff](req.Payload)
	if err != nil || handoff.Scope != b.ScopeID || handoff.From != b.PeerPin || handoff.To != b.LocalPin {
		return nil, store.ErrAnalyzerOwnershipFence
	}
	previous := b.OwnerPin == b.PeerPin && handoff.Epoch == b.Epoch+1 && anchor.ReadyEpoch == handoff.Epoch
	recovery := b.OwnerPin == b.LocalPin && handoff.Epoch == b.Epoch && anchor.Phase == "active"
	if !previous && !recovery {
		return nil, store.ErrAnalyzerOwnershipFence
	}
	if recovery {
		status, err := c.Store.AnalyzerOwnerStatus(ctx, account)
		if err != nil {
			return nil, err
		}
		if status.Phase == "active" && status.Binding == b {
			if status.Checkpoint < anchor.Checkpoint {
				return nil, store.ErrAnalyzerOwnershipFence
			}
			// Verify the exact persisted checkpoint before acknowledging the retry. The
			// successor may already have recorded newer attempts in its private anchor.
			if err := c.Store.InstallAnalyzerHandoff(ctx, account, handoff.From, handoff); err != nil {
				return nil, err
			}
			return json.Marshal(analyzerOwnerWitness{Scope: b.ScopeID, Owner: b.LocalPin, Epoch: b.Epoch})
		}
		if anchor.ReadyEpoch != handoff.Epoch || anchor.Checkpoint != handoff.Checkpoint {
			return nil, store.ErrAnalyzerOwnershipFence
		}
	}
	if _, err := c.activeAnalyzerProfile(ctx, store.GlobalProfile); err != nil || !c.analyzerOwnerReady() {
		return nil, store.ErrAnalyzerOwnershipFence
	}
	anchor.Binding.OwnerPin, anchor.Binding.Epoch = handoff.To, handoff.Epoch
	anchor.Phase = "active"
	anchor.Checkpoint = handoff.Checkpoint
	if err := c.setAnalyzerOwnerAnchor(anchor); err != nil {
		return nil, err
	}
	if err := c.Store.InstallAnalyzerHandoff(ctx, account, handoff.From, handoff); err != nil {
		return nil, err
	}
	anchor.ReadyEpoch = 0
	if err := c.setAnalyzerOwnerAnchor(anchor); err != nil {
		return nil, err
	}
	c.wakeReminderLoop()
	return json.Marshal(analyzerOwnerWitness{Scope: handoff.Scope, Owner: handoff.To, Epoch: handoff.Epoch})
}

func (c *Core) transferAnalyzerOwner(ctx context.Context, account, device, peer string) error {
	c.analyzerOwnerMu.Lock()
	anchor, found := c.analyzerOwnerAnchors[account]
	c.analyzerOwnerMu.Unlock()
	b := anchor.Binding
	if !found || b.LocalPin != device || b.PeerPin != peer {
		return store.ErrAnalyzerOwnershipScope
	}
	if anchor.Phase == "active" {
		if b.OwnerPin != device {
			return store.ErrAnalyzerOwnershipFence
		}
		proposal := analyzerOwnerWitness{Scope: b.ScopeID, Owner: peer, Epoch: b.Epoch + 1}
		payload, _ := json.Marshal(proposal)
		raw, err := c.deviceSync.CallAnalyzerOwnership(ctx, peer, devicesync.AnalyzerOwnershipRequest{
			Action: devicesync.AnalyzerOwnerPrepareTransfer, Scope: b.ScopeID, Payload: payload,
		})
		if err != nil {
			return err
		}
		witness, err := decodeAnalyzerOwnerPayload[analyzerOwnerWitness](raw)
		if err != nil || witness != proposal {
			return store.ErrAnalyzerOwnershipFence
		}
	}
	handoff, err := c.advanceAnalyzerOwnerFence(ctx, account, anchor)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(handoff)
	if err != nil {
		return err
	}
	raw, err := c.deviceSync.CallAnalyzerOwnership(ctx, peer, devicesync.AnalyzerOwnershipRequest{
		Action: devicesync.AnalyzerOwnerApplyTransfer, Scope: b.ScopeID, Payload: payload,
	})
	if err != nil {
		return err
	}
	ack, err := decodeAnalyzerOwnerPayload[analyzerOwnerWitness](raw)
	if err != nil || ack != (analyzerOwnerWitness{Scope: handoff.Scope, Owner: peer, Epoch: handoff.Epoch}) {
		return store.ErrAnalyzerOwnershipFence
	}
	c.analyzerOwnerMu.Lock()
	defer c.analyzerOwnerMu.Unlock()
	prior := c.analyzerOwnerAnchors[account]
	if prior.Phase != "fenced" || prior.Binding.Epoch != handoff.Epoch || prior.Binding.OwnerPin != peer {
		return store.ErrAnalyzerOwnershipFence
	}
	prior.AwaitingAck = false
	return c.setAnalyzerOwnerAnchor(prior)
}

func (c *Core) advanceAnalyzerOwnerFence(ctx context.Context, account string, prior analyzerOwnerAnchor) (store.AnalyzerOwnerHandoff, error) {
	c.analyzerOwnerMu.Lock()
	defer c.analyzerOwnerMu.Unlock()
	anchor := c.analyzerOwnerAnchors[account]
	if anchor != prior {
		return store.AnalyzerOwnerHandoff{}, store.ErrAnalyzerOwnershipFence
	}
	b := anchor.Binding
	if anchor.Phase == "active" {
		if err := c.Store.DrainAnalyzerOwner(ctx, b); err != nil {
			return store.AnalyzerOwnerHandoff{}, err
		}
		anchor.Phase = "draining"
		if err := c.setAnalyzerOwnerAnchor(anchor); err != nil {
			return store.AnalyzerOwnerHandoff{}, err
		}
	}
	if anchor.Phase != "draining" && (anchor.Phase != "fenced" || !anchor.AwaitingAck) {
		return store.AnalyzerOwnerHandoff{}, store.ErrAnalyzerOwnershipFence
	}
	if anchor.Phase == "draining" && (c.analyzerWorking.Load() != nil || !c.nativeAnalyzer.Idle()) {
		return store.AnalyzerOwnerHandoff{}, errAnalyzerOwnerDraining
	}
	handoff, err := c.Store.FenceAnalyzerOwner(ctx, account, b.LocalPin, b.PeerPin)
	if err != nil {
		return handoff, err
	}
	anchor.Phase, anchor.AwaitingAck = "fenced", true
	anchor.Binding.OwnerPin, anchor.Binding.Epoch = handoff.To, handoff.Epoch
	anchor.Checkpoint = handoff.Checkpoint
	return handoff, c.setAnalyzerOwnerAnchor(anchor)
}

func (c *Core) resumeAnalyzerOwnerPeer(ctx context.Context, peer string) {
	if c.receiptPolicy().Incognito || c.deviceSync == nil {
		return
	}
	device, err := c.deviceSync.AnalyzerOwnershipIdentity(peer)
	if err != nil {
		return
	}
	if _, err := c.activeAnalyzerProfile(ctx, store.GlobalProfile); err != nil {
		return
	}
	c.analyzerOwnerMu.Lock()
	var resumes []analyzerOwnerAnchor
	for _, anchor := range c.analyzerOwnerAnchors {
		if anchor.Binding.PeerPin == peer && anchor.Binding.LocalPin == device {
			resumes = append(resumes, anchor)
		}
	}
	c.analyzerOwnerMu.Unlock()
	var changed bool
	for _, anchor := range resumes {
		b := anchor.Binding
		if anchor.Phase == "staged" && b.OwnerPin == peer && !anchor.Accepted {
			account, err := c.reads.GetAccount(ctx, b.AccountID)
			if err == nil && c.analyzerOwnerAccount(account) {
				if err := c.acceptAnalyzerOwner(ctx, account, device, peer, b.ScopeID); err == nil {
					changed = true
				}
			}
			continue
		}
		if anchor.Phase == "draining" || anchor.AwaitingAck {
			if err := c.transferAnalyzerOwner(ctx, b.AccountID, device, peer); err == nil {
				changed = true
			}
			continue
		}
		if anchor.Phase != "active" || b.OwnerPin != device {
			continue
		}
		status, err := c.Store.AnalyzerOwnerStatus(ctx, b.AccountID)
		if err != nil || status.Verified || status.Binding != b || status.Phase != "active" || status.Checkpoint < anchor.Checkpoint {
			continue
		}
		probe, err := c.probeAnalyzerOwner(ctx, peer, b.ScopeID)
		if err != nil || probe.Witness == nil || *probe.Witness != (analyzerOwnerWitness{Scope: b.ScopeID, Owner: device, Epoch: b.Epoch}) {
			continue
		}
		c.analyzerOwnerMu.Lock()
		if current := c.analyzerOwnerAnchors[b.AccountID]; current == anchor && !c.receiptPolicy().Incognito {
			if err := c.Store.ReverifyAnalyzerOwner(ctx, b, anchor.Checkpoint); err == nil {
				c.wakeReminderLoop()
				changed = true
			}
		}
		c.analyzerOwnerMu.Unlock()
	}
	if changed {
		c.publish(map[string]any{"type": "devicesync.changed"})
	}
}
