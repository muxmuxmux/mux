package devicesync

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"most/core/contactsync"
)

func TestContactSyncDefaultsToCombinedPair(t *testing.T) {
	for _, purpose := range []string{"", PurposeMessages, purposeBoth} {
		t.Run(purpose+"_pair", func(t *testing.T) {
			var aEnabled, bEnabled atomic.Bool
			var aApplied, bApplied atomic.Int64
			contactOptions := func(enabled *atomic.Bool, applied *atomic.Int64) *ContactOptions {
				return &ContactOptions{
					Enabled: func(context.Context, string, string) (bool, error) { return enabled.Load(), nil },
					Enable: func(_ context.Context, _, _ string) error {
						enabled.Store(true)
						return nil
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
				if aEnabled.Load() || bEnabled.Load() {
					t.Fatal("single-purpose pairing initialized contact sync")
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
			await(t, func() bool { return aApplied.Load() > 0 && bApplied.Load() > 0 })
			if err := a.Unpair(bPeer.ID); err != nil || aEnabled.Load() {
				t.Fatalf("unpair did not revoke the dataset: %v", err)
			}
		})
	}
}

func TestContactSyncNegotiatesOrderedVersionWithLegacyFallback(t *testing.T) {
	for _, test := range []struct {
		name    string
		ordered bool
		want    int
	}{{"ordered", true, contactsync.OrderedVersion}, {"legacy", false, contactsync.Version}} {
		t.Run(test.name, func(t *testing.T) {
			var aVersion, bVersion atomic.Int32
			options := func(version *atomic.Int32, ordered bool) *ContactOptions {
				export := func(v int) func(context.Context, string, string) (contactsync.Snapshot, error) {
					return func(context.Context, string, string) (contactsync.Snapshot, error) {
						return contactsync.Snapshot{Version: v, Generation: strings.Repeat("a", 32), Revision: 1,
							Decisions: []contactsync.Decision{}}, nil
					}
				}
				opts := &ContactOptions{
					Enabled: func(context.Context, string, string) (bool, error) { return true, nil },
					Enable:  func(context.Context, string, string) error { return nil },
					Remove:  func(context.Context, string) error { return nil },
					Export:  export(contactsync.Version),
					Apply: func(_ context.Context, _, _ string, snapshot contactsync.Snapshot) (bool, error) {
						version.Store(int32(snapshot.Version))
						return false, nil
					},
					Change: func() {},
				}
				if ordered {
					opts.ExportOrdered = export(contactsync.OrderedVersion)
				}
				return opts
			}
			a := testHistory().openWithData(t, (&chatFixture{}).options(), options(&aVersion, true))
			b := testHistory().openWithData(t, (&chatFixture{}).options(), options(&bVersion, test.ordered))
			pairDefaultFollowupFixtures(t, a, b)
			await(t, func() bool {
				return aVersion.Load() == int32(test.want) && bVersion.Load() == int32(test.want)
			})
		})
	}
}
