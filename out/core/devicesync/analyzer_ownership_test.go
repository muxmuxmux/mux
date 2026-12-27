package devicesync

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAnalyzerOwnershipTransportAuthenticatesAndBindsSignedTransfer(t *testing.T) {
	for _, fixture := range []struct {
		name, purpose string
		old           bool
	}{{"messages only", PurposeMessages, false}, {"old combined", purposeBoth, true}, {"modern combined", purposeBoth, false}} {
		t.Run(fixture.name, func(t *testing.T) {
			var transfers atomic.Int64
			options := &AnalyzerOwnershipOptions{Handle: func(_ context.Context, device, peer string, req AnalyzerOwnershipRequest) (json.RawMessage, error) {
				if len(device) != 64 || len(peer) != 64 || device == peer {
					t.Error("ownership callback did not receive the exact distinct TLS peers")
				}
				if req.Action == AnalyzerOwnerApplyTransfer {
					transfers.Add(1)
				}
				return json.RawMessage(`{"accepted":true}`), nil
			}}
			aOptions := options
			if fixture.old {
				aOptions = nil
			}
			a := testHistory().openWithDatasets(t, (&chatFixture{}).options(), nil, nil, nil, aOptions)
			b := testHistory().openWithDatasets(t, (&chatFixture{}).options(), nil, nil, nil, options)
			invite, err := a.InviteFor("Fixture A", testAddress, fixture.purpose)
			if err != nil {
				t.Fatal(err)
			}
			peer, err := b.Pair(t.Context(), "Fixture B", invite.Invite, testAddress)
			if err != nil {
				t.Fatal(err)
			}
			probe := AnalyzerOwnershipRequest{Action: AnalyzerOwnerProbe}
			_, err = b.CallAnalyzerOwnership(t.Context(), peer.ID, probe)
			if fixture.purpose == PurposeMessages {
				if !errors.Is(err, ErrPeerNotFound) {
					t.Fatalf("messages-only grant entered Analyzer ownership: %v", err)
				}
				return
			}
			if fixture.old {
				if !errors.Is(err, ErrAnalyzerOwnershipUnsupported) {
					t.Fatalf("old history-capable peer was mistaken for an owner: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			transfer := AnalyzerOwnershipRequest{Action: AnalyzerOwnerApplyTransfer, Scope: strings.Repeat("a", 64),
				Payload: json.RawMessage(`{"opaque":"checkpoint"}`)}
			if _, err := b.CallAnalyzerOwnership(t.Context(), peer.ID, transfer); err != nil || transfers.Load() != 1 {
				t.Fatalf("signed checkpoint did not reach paired handler exactly once: %v", err)
			}
			b.mu.Lock()
			identity, record := b.identity, b.peers[peer.ID].peerRecord
			b.mu.Unlock()
			transfer.Version, transfer.Cert, transfer.Sig = 1, identity.Leaf.Raw, make([]byte, 64)
			var reply AnalyzerOwnershipReply
			if err := b.peerCall(t.Context(), identity, record, analyzerOwnershipPath, transfer, &reply, analyzerOwnershipLimit); !errors.Is(err, ErrUntrusted) || transfers.Load() != 1 {
				t.Fatalf("altered signature reached the ownership handler: %v", err)
			}
		})
	}
}
