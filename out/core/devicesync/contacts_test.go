package devicesync

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"most/core/contactsync"
)

func TestContactSyncRequiresCombinedPairAndSeparateConsent(t *testing.T) {
	for _, purpose := range []string{"", PurposeMessages, purposeBoth} {
		t.Run(purpose+"_pair", func(t *testing.T) {
			var aEnabled, bEnabled atomic.Bool
			var aApplied, bApplied atomic.Int64
			contactOptions := func(enabled *atomic.Bool, applied *atomic.Int64) *ContactOptions {
				return &ContactOptions{
					Enabled: func(context.Context, string, string) (bool, error) { return enabled.Load(), nil },
					Set: func(_ context.Context, _, _ string, value bool) (bool, error) {
						return enabled.Swap(value) != value, nil
					},
					Remove: func(context.Context, string) error { enabled.Store(false); return nil },
					Export: func(context.Context, string, string) (contactsync.Snapshot, error) {
						return contactsync.Snapshot{Version: 1, Generation: strings.Repeat("a", 32), Revision: 1, Decisions: []contactsync.Decision{}}, nil
					},
					Apply: func(context.Context, string, string, contactsync.Snapshot) (bool, error) {
						return applied.Add(1) == 1, nil
					},
					Change: func() {},
				}
			}
			aHistory, bHistory := testHistory("fictional A"), testHistory("fictional B")
			aHistory.progress, bHistory.progress = "caught_up", "caught_up"
			a, b := aHistory.openWithData(t, (&chatFixture{}).options(), contactOptions(&aEnabled, &aApplied)),
				bHistory.openWithData(t, (&chatFixture{}).options(), contactOptions(&bEnabled, &bApplied))
			invite, err := a.InviteFor("Fixture desktop", testAddress, purpose)
			if err != nil {
				t.Fatal(err)
			}
			aPeer, err := b.Pair(t.Context(), "Fixture phone", invite.Invite, testAddress)
			if err != nil {
				t.Fatal(err)
			}
			bPeer := a.Status().Peers[0]
			await(t, func() bool { return a.Status().Peers[0].Connected && b.Status().Peers[0].Connected })
			if purpose != purposeBoth {
				if err := b.SetContactSync(aPeer.ID, true); !errors.Is(err, ErrPeerNotFound) {
					t.Fatalf("single-purpose pairing enabled contacts: %v", err)
				}
				b.mu.Lock()
				record, identity := b.peers[aPeer.ID].peerRecord, b.identity
				b.mu.Unlock()
				var snapshot contactsync.Snapshot
				if err := b.peerCall(t.Context(), identity, record, contactsPath, struct{}{}, &snapshot, contactsync.MaxBytes); !errors.Is(err, ErrUntrusted) {
					t.Fatalf("single-purpose trust fetched contact snapshot: %v", err)
				}
				return
			}
			if err := b.SetContactSync(aPeer.ID, true); err != nil {
				t.Fatal(err)
			}
			await(t, func() bool { return b.Status().Peers[0].ContactStatus == "waiting" })
			if status := b.Status().Peers[0]; !status.Connected || status.ReceivingHistory != "caught_up" || bApplied.Load() != 0 {
				t.Fatalf("remote opt-out affected history or allowed contact data: %+v", status)
			}
			if err := a.SetContactSync(bPeer.ID, true); err != nil {
				t.Fatal(err)
			}
			if err := b.Sync(aPeer.ID); err != nil {
				t.Fatal(err)
			}
			await(t, func() bool { return aApplied.Load() > 0 && bApplied.Load() > 0 })
			if err := a.Unpair(bPeer.ID); err != nil || aEnabled.Load() {
				t.Fatalf("unpair did not revoke the dataset: %v", err)
			}
		})
	}
}
