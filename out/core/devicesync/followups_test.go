package devicesync

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"most/core/followupsync"
)

func TestFollowupSyncPreservesHistoryForMessagesOnlyLegacyAndOptOutPeers(t *testing.T) {
	for _, fixture := range []struct {
		name, purpose string
		legacy        bool
	}{{"messages only", PurposeMessages, false}, {"legacy combined", purposeBoth, true}, {"enrolled combined", purposeBoth, false}} {
		t.Run(fixture.name, func(t *testing.T) {
			var aGrant, bGrant atomic.Pointer[string]
			var aApplied, bApplied atomic.Int64
			options := func(grant *atomic.Pointer[string], applied *atomic.Int64) *FollowupOptions {
				return &FollowupOptions{
					Set: func(_ context.Context, _, _, coordinator string, enabled bool) error {
						if enabled {
							grant.Store(&coordinator)
						} else {
							grant.Store(nil)
						}
						return nil
					},
					Request: func(context.Context, string, string) (followupsync.Request, error) {
						if current := grant.Load(); current != nil {
							return followupsync.Request{Version: 1, Coordinator: *current}, nil
						}
						return followupsync.Request{}, followupsync.ErrDisabled
					},
					Export: func(_ context.Context, _, _ string, request followupsync.Request) (followupsync.Batch, error) {
						if current := grant.Load(); current != nil && *current == request.Coordinator {
							return followupsync.Batch{Version: 1, Coordinator: *current, Generation: strings.Repeat("a", 32), Changes: []followupsync.Change{}}, nil
						}
						return followupsync.Batch{}, followupsync.ErrDisabled
					},
					Apply: func(context.Context, string, string, followupsync.Batch) error { applied.Add(1); return nil },
				}
			}
			aOptions := options(&aGrant, &aApplied)
			if fixture.legacy {
				aOptions = nil
			}
			aHistory, bHistory := testHistory("fixture A"), testHistory("fixture B")
			aHistory.progress, bHistory.progress = "caught_up", "caught_up"
			a := aHistory.openWithOwnDeviceChats(t, (&chatFixture{}).options(), nil, nil, aOptions)
			b := bHistory.openWithOwnDeviceChats(t, (&chatFixture{}).options(), nil, nil, options(&bGrant, &bApplied))
			invite, err := a.InviteFor("Fixture desktop", testAddress, fixture.purpose)
			if err != nil {
				t.Fatal(err)
			}
			aPeer, err := b.Pair(t.Context(), "Fixture phone", invite.Invite, testAddress)
			if err != nil {
				var route peerRouteError
				errors.As(err, &route)
				t.Fatalf("pair: %v (%v)", err, route.cause)
			}
			bPeer := a.Status().Peers[0]
			if fixture.purpose == PurposeMessages {
				if err := b.SetFollowupSync(aPeer.ID, false, true); !errors.Is(err, ErrPeerNotFound) {
					t.Fatalf("messages-only grant enabled Follow-up sync: %v", err)
				}
				return
			}
			if err := b.SetFollowupSync(aPeer.ID, false, true); err != nil {
				t.Fatal(err)
			}
			await(t, func() bool { return b.Status().Peers[0].FollowupStatus == "waiting" })
			if status := b.Status().Peers[0]; !status.Connected || status.ReceivingHistory != "caught_up" || bApplied.Load() != 0 {
				t.Fatal("missing or legacy consent affected ordinary history or allowed Follow-up data")
			}
			if fixture.legacy {
				return
			}
			if err := a.SetFollowupSync(bPeer.ID, true, true); err != nil {
				t.Fatal(err)
			}
			if err := b.Sync(aPeer.ID); err != nil {
				t.Fatal(err)
			}
			await(t, func() bool { return aApplied.Load() > 0 && bApplied.Load() > 0 })
			if a.FollowupReviewDevice(t.Context()) == "" || b.FollowupReviewDevice(t.Context()) != "" {
				t.Fatal("replicas disagreed on which device can invoke the local model")
			}
			if err := a.Unpair(bPeer.ID); err != nil || aGrant.Load() != nil || a.FollowupReviewDevice(t.Context()) != "" {
				t.Fatalf("device revocation left the dataset or model grant active: %v", err)
			}
		})
	}
}
