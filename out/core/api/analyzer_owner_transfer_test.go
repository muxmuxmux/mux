package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"most/core/devicesync"
	"most/core/store"
)

func TestAnalyzerOwnershipLostTransferAckAfterSuccessorAttempt(t *testing.T) {
	base := time.Date(2026, 12, 11, 13, 0, 0, 0, time.UTC)
	c, _ := newBareCoreWith(t, func() time.Time { return base }, time.UTC)
	ctx := c.ctx
	c.cfg.AnalyzerOwnershipDir = t.TempDir()
	c.analyzerOwnerAnchors = make(map[string]analyzerOwnerAnchor)
	provider := muxAIProvider{ID: "muxai:transfer-fixture", Kind: "endpoint", Label: "Fictional",
		BaseURL: "http://127.0.0.1:1/v1", Model: "fictional-model", Ready: true}
	if err := c.saveMuxAIProviders([]muxAIProvider{provider}); err != nil {
		t.Fatal(err)
	}
	writeAnalyzerFixtureSelection(t, c, provider.ID, "transfer-fixture")
	profile := store.GlobalProfile
	const account = "telegram:80001"
	old, replacement, scope := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	binding := store.AnalyzerOwnerBinding{AccountID: account, ScopeID: scope, LocalPin: replacement, PeerPin: old, OwnerPin: old, Epoch: 1}
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: "telegram", BridgeID: "telegram", LoginID: "80001"}); err != nil {
		t.Fatal(err)
	}
	if err := c.Store.StageAnalyzerOwner(ctx, binding, base.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := c.setAnalyzerOwnerAnchor(analyzerOwnerAnchor{Binding: binding, Phase: "staged", Accepted: true, ReadyEpoch: 2}); err != nil {
		t.Fatal(err)
	}
	handoff := store.AnalyzerOwnerHandoff{Scope: scope, From: old, To: replacement, Epoch: 2, Cutover: base.UnixMilli(),
		Receipts: []store.AnalyzerOwnerReceipt{}, Pending: []store.AnalyzerOwnerPending{}}
	apply := func(checkpoint store.AnalyzerOwnerHandoff) (analyzerOwnerWitness, error) {
		t.Helper()
		payload, _ := json.Marshal(checkpoint)
		// Device Sync's pinned TLS handler tests the signature before this Core RPC callback.
		raw, err := c.serveAnalyzerOwner(ctx, replacement, old, devicesync.AnalyzerOwnershipRequest{
			Version: 1, Action: devicesync.AnalyzerOwnerApplyTransfer, Scope: scope, Payload: payload,
		})
		if err != nil {
			return analyzerOwnerWitness{}, err
		}
		return decodeAnalyzerOwnerPayload[analyzerOwnerWitness](raw)
	}
	want := analyzerOwnerWitness{Scope: scope, Owner: replacement, Epoch: 2}
	if _, err := apply(handoff); !errors.Is(err, store.ErrAnalyzerOwnershipFence) {
		t.Fatalf("initial transfer without Analyzer approval was not fenced: %v", err)
	}
	status, err := c.analyzerStatus(ctx, profile)
	if err != nil || status.Enabled || status.ProviderApproval == "" {
		t.Fatalf("unexpected provider approval before transfer: %+v, %v", status, err)
	}
	on := true
	if err := c.setAnalyzerEnabled(ctx, profile, analyzerReadbackParams{Profile: profile, Generation: &status.Generation, Enabled: &on, Approval: status.ProviderApproval}); err != nil {
		t.Fatal(err)
	}
	approved, err := c.Store.AnalyzerScope(ctx, profile)
	if err != nil || !approved.Enabled || approved.Approval == "" {
		t.Fatalf("the replacement did not record provider approval: %v", err)
	}
	if got, err := apply(handoff); err != nil || got != want {
		t.Fatalf("successor did not commit the initial transfer: %v", err)
	}
	conversation, _, err := c.Store.EnsureConversation(ctx, "fictional-direct-route", account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	item := &store.Item{AccountID: account, ConversationID: conversation, Kind: "message", NativeID: "fictional-post-transfer-event", TS: base.UnixMilli()}
	if _, err := c.Store.InsertItem(ctx, item, false); err != nil {
		t.Fatal(err)
	}
	ref := store.AnalyzerRef{ItemID: item.ID, ConversationID: conversation, Fingerprint: analyzerFingerprint(item)}
	if err := c.Store.RememberAnalyzerOwnerSource(ctx, account, item.NativeID, ref); err != nil {
		t.Fatal(err)
	}
	if err := c.Store.QueueAnalyzerRef(ctx, profile, approved.Generation, ref, base.UnixMilli(), false); err != nil {
		t.Fatal(err)
	}
	batch, err := c.Store.ReserveManualAnalyzerBatch(ctx, store.GlobalProfile, base)
	if err != nil || batch.ID == 0 {
		t.Fatalf("successor could not reserve new work: %v", err)
	}
	if charged, err := c.Store.ChargeAnalyzerCall(ctx, batch, base); err != nil || !charged {
		t.Fatalf("successor did not record a new attempt: %v", err)
	}
	if err := c.recordAnalyzerOwnerDispatch(ctx, batch, batch.Refs); err != nil {
		t.Fatal(err)
	}
	if a := c.analyzerOwnerAnchors[account]; a.Checkpoint != 1 || a.Binding.OwnerPin != replacement {
		t.Fatal("successor's private high-water record did not advance")
	}
	path := filepath.Join(c.cfg.AnalyzerOwnershipDir, analyzerOwnerAnchorFile)
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	off := false
	if err := c.setAnalyzerEnabled(ctx, profile, analyzerReadbackParams{Profile: profile, Generation: &approved.Generation, Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if c.analyzerOwnerReady() {
		t.Fatal("the paused replacement still appears ready")
	}
	if got, err := apply(handoff); err != nil || got != want {
		t.Fatalf("retrying the exact lost acknowledgement failed after a successor attempt: %v", err)
	}
	wrong := handoff
	wrong.Cutover++
	if _, err := apply(wrong); !errors.Is(err, store.ErrAnalyzerOwnershipFence) {
		t.Fatalf("changed checkpoint with the same epoch was acknowledged: %v", err)
	}
	readback, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(current, readback) {
		t.Fatal("replaying the old transfer rewrote the successor's saved attempt watermark")
	}
}
