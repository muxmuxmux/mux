package devicesync

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"most/core/pinsync"
)

func TestDeviceChatPinsNegotiateOnlyAcrossCombinedLinks(t *testing.T) {
	for _, fixture := range []struct {
		name       string
		compatible bool
		purpose    string
		status     string
	}{
		{"combined", true, purposeBoth, "caught_up"},
		{"older peer", false, purposeBoth, "unsupported"},
		{"messages only", true, PurposeMessages, ""},
		{"history only", true, "", ""},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			var aReceived, bReceived atomic.Int64
			pinFixture := func(receipts *atomic.Int64) *ChatPinOptions {
				return &ChatPinOptions{
					Export: func(context.Context, string, string) (pinsync.Snapshot, error) {
						return pinsync.Snapshot{Version: pinsync.Version, Generation: strings.Repeat("a", 32), Revision: 1, Pins: []pinsync.Pin{
							{Key: strings.Repeat("c", 64), Clock: 42, Pinned: true},
						}}, nil
					},
					Apply: func(_ context.Context, _, _ string, snapshot pinsync.Snapshot) (bool, error) {
						if _, err := snapshot.Encode(); err != nil {
							return false, err
						}
						receipts.Add(1)
						return true, nil
					},
					Remove: func(context.Context, string) error { return nil },
					Change: func() {},
				}
			}
			a := testHistory().openWithDatasets(t, (&chatFixture{}).options(), nil, nil, nil, nil, pinFixture(&aReceived))
			var bPins *ChatPinOptions
			if fixture.compatible {
				bPins = pinFixture(&bReceived)
			}
			b := testHistory().openWithDatasets(t, (&chatFixture{}).options(), nil, nil, nil, nil, bPins)
			invite, err := a.InviteFor("Fixture Desktop", testAddress, fixture.purpose)
			if err != nil {
				t.Fatal(err)
			}
			remote, err := b.Pair(t.Context(), "Fixture Phone", invite.Invite, testAddress)
			if err != nil {
				t.Fatal(err)
			}
			await(t, func() bool {
				p := a.Status().Peers[0]
				return p.Connected && p.ChatPinStatus == fixture.status
			})
			if fixture.status == "caught_up" {
				await(t, func() bool { return aReceived.Load() > 0 && bReceived.Load() > 0 })
				return
			}
			if fixture.purpose != purposeBoth {
				b.mu.Lock()
				identity, record := b.identity, b.peers[remote.ID].peerRecord
				b.mu.Unlock()
				var snapshot pinsync.Snapshot
				if err := b.peerCall(t.Context(), identity, record, chatPinsPath, struct{}{}, &snapshot, pinsync.MaxBytes); !errors.Is(err, ErrUntrusted) {
					t.Fatalf("non-combined peer could read chat pins: %v", err)
				}
			}
			if aReceived.Load() != 0 || bReceived.Load() != 0 {
				t.Fatal("unsupported link applied a pin snapshot")
			}
		})
	}
}
