package devicesync

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"most/core/followupsync"
	"most/core/store"
)

func defaultFollowupFixture(t *testing.T, native bool) (*store.Store, *FollowupOptions) {
	t.Helper()
	db, err := store.SchemaTemplate(t.Context(), store.CurrentSchemaVersion())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	s := store.New(db)
	return s, &FollowupOptions{Request: s.FollowupSyncRequest, Set: s.SetFollowupSync, Export: s.FollowupSyncExport,
		Apply: func(ctx context.Context, device, peer string, batch followupsync.Batch) error {
			_, err := s.FollowupSyncApply(ctx, device, peer, batch, time.Now().UnixMilli())
			return err
		},
		Defaults: &FollowupDefaultOptions{State: s.FollowupSyncDefault, Enable: s.EnableFollowupSyncDefault,
			NativeReady: func() bool { return native }}}
}

func TestFollowupSyncDefaultsEnrollFreshAndExistingOwnDevices(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "fresh pair"
		if existing {
			name = "existing pair upgrades"
		}
		t.Run(name, func(t *testing.T) {
			sa, aData := defaultFollowupFixture(t, false)
			sb, bData := defaultFollowupFixture(t, true)
			ap, bp := testHistory("fixture A"), testHistory("fixture B")
			if existing {
				aLegacy, bLegacy := *aData, *bData
				aLegacy.Defaults, bLegacy.Defaults = nil, nil
				a, b := ap.openWithDatasets(t, (&chatFixture{}).options(), nil, nil, &aLegacy, nil),
					bp.openWithDatasets(t, (&chatFixture{}).options(), nil, nil, &bLegacy, nil)
				pairDefaultFollowupFixtures(t, a, b)
				a.Close()
				b.Close()
			}
			for _, entry := range []struct {
				s     *store.Store
				title string
			}{{sa, "Fictional A"}, {sb, "Fictional B"}} {
				_, err := entry.s.SaveInboxFollowup(t.Context(), store.GlobalProfile, store.InboxFollowup{
					InboxFollowupState: store.InboxFollowupState{Title: entry.title, Status: "open"}}, time.Now().UnixMilli(), "Fixture")
				if err != nil {
					t.Fatal(err)
				}
			}
			a, b := ap.openWithDatasets(t, (&chatFixture{}).options(), nil, nil, aData, nil),
				bp.openWithDatasets(t, (&chatFixture{}).options(), nil, nil, bData, nil)
			if !existing {
				pairDefaultFollowupFixtures(t, a, b)
			}
			await(t, func() bool {
				for _, s := range []*store.Store{sa, sb} {
					rows, err := s.InboxFollowups(t.Context(), store.GlobalProfile, false, "", 0, 0, 4)
					if err != nil || len(rows) != 2 {
						return false
					}
				}
				return true
			})
			if got := a.FollowupCoordinator(t.Context(), a.Status().Peers[0].ID); got != "peer" {
				t.Fatalf("device without native Analyzer was made coordinator: %q", got)
			}
			if got := b.FollowupCoordinator(t.Context(), b.Status().Peers[0].ID); got != "local" {
				t.Fatalf("ready native coordinator was not agreed: %q", got)
			}
		})
	}
}

func pairDefaultFollowupFixtures(t *testing.T, a, b *Node[string]) {
	t.Helper()
	invite, err := a.InviteFor("Fixture desktop", testAddress, purposeBoth)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Pair(t.Context(), "Fixture Android", invite.Invite, testAddress); err != nil {
		t.Fatal(err)
	}
}

func TestFollowupSyncDefaultWithoutNativeReadinessSurvivesRetry(t *testing.T) {
	_, aData := defaultFollowupFixture(t, false)
	_, bData := defaultFollowupFixture(t, false)
	var retried, readyA, readyB atomic.Bool
	var aApplied, bApplied atomic.Int64
	aData.Defaults.NativeReady, bData.Defaults.NativeReady = readyA.Load, readyB.Load
	for _, entry := range []struct {
		options *FollowupOptions
		applied *atomic.Int64
	}{{aData, &aApplied}, {bData, &bApplied}} {
		apply := entry.options.Apply
		entry.options.Apply = func(ctx context.Context, device, peer string, batch followupsync.Batch) error {
			if err := apply(ctx, device, peer, batch); err != nil {
				return err
			}
			entry.applied.Add(1)
			return nil
		}
	}
	for _, data := range []*FollowupOptions{aData, bData} {
		enable := data.Defaults.Enable
		data.Defaults.Enable = func(ctx context.Context, device, peer, role string) error {
			if err := enable(ctx, device, peer, role); err != nil {
				return err
			}
			if retried.CompareAndSwap(false, true) {
				return context.DeadlineExceeded // Persisted choice with a lost first response.
			}
			return nil
		}
	}
	a, b := testHistory().openWithDatasets(t, (&chatFixture{}).options(), nil, nil, aData, nil),
		testHistory().openWithDatasets(t, (&chatFixture{}).options(), nil, nil, bData, nil)
	pairDefaultFollowupFixtures(t, a, b)
	aID, bID := b.Status().Peers[0].ID, a.Status().Peers[0].ID
	await(t, retried.Load)
	if err := a.Sync(bID); err != nil {
		t.Fatal(err)
	}
	if err := b.Sync(aID); err != nil {
		t.Fatal(err)
	}
	await(t, func() bool {
		return a.Status().Peers[0].FollowupStatus == "caught_up" && b.Status().Peers[0].FollowupStatus == "caught_up"
	})
	want := min(aID, bID)
	assertRoles := func() {
		t.Helper()
		ar, errA := aData.Request(t.Context(), aID, bID)
		br, errB := bData.Request(t.Context(), bID, aID)
		if errA != nil || errB != nil || ar.Coordinator != want || br.Coordinator != want {
			t.Fatal("compatible pair without native readiness did not keep a deterministic agreed role")
		}
	}
	assertRoles()
	aBefore, bBefore := aApplied.Load(), bApplied.Load()
	if want == aID {
		readyB.Store(true)
	} else {
		readyA.Store(true)
	}
	if err := a.Sync(bID); err != nil {
		t.Fatal(err)
	}
	if err := b.Sync(aID); err != nil {
		t.Fatal(err)
	}
	await(t, func() bool { return aApplied.Load() > aBefore && bApplied.Load() > bBefore })
	assertRoles()
}

func TestFollowupSyncDefaultDoesNotEnrollMessagesOnlyOrIncognito(t *testing.T) {
	for _, incognito := range []bool{false, true} {
		name, purpose := "messages only", PurposeMessages
		if incognito {
			name, purpose = "Incognito", purposeBoth
		}
		t.Run(name, func(t *testing.T) {
			_, aData := defaultFollowupFixture(t, false)
			_, bData := defaultFollowupFixture(t, true)
			ap, bp := testHistory(), testHistory()
			if incognito {
				aLegacy, bLegacy := *aData, *bData
				aLegacy.Defaults, bLegacy.Defaults = nil, nil
				a, b := ap.openWithDatasets(t, (&chatFixture{}).options(), nil, nil, &aLegacy, nil),
					bp.openWithDatasets(t, (&chatFixture{}).options(), nil, nil, &bLegacy, nil)
				pairDefaultFollowupFixtures(t, a, b)
				a.Close()
				b.Close()
				ap.allowed.Store(false)
			}
			a, b := ap.openWithDatasets(t, (&chatFixture{}).options(), nil, nil, aData, nil),
				bp.openWithDatasets(t, (&chatFixture{}).options(), nil, nil, bData, nil)
			if !incognito {
				invite, err := a.InviteFor("Fixture Desktop", testAddress, purpose)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := b.Pair(t.Context(), "Fixture Android", invite.Invite, testAddress); err != nil {
					t.Fatal(err)
				}
			}
			aID, bID := b.Status().Peers[0].ID, a.Status().Peers[0].ID
			if incognito {
				await(t, func() bool { return a.Status().Peers[0].FollowupStatus == "paused" })
			} else {
				b.mu.Lock()
				identity, record := b.identity, b.peers[aID].peerRecord
				b.mu.Unlock()
				var policy followupDefaultPolicy
				if err := b.peerCall(t.Context(), identity, record, followupDefaultPath,
					followupDefaultQuery{Version: 1}, &policy, 4096); !errors.Is(err, ErrUntrusted) {
					t.Fatalf("messages-only peer gained the Follow-up defaults endpoint: %v", err)
				}
			}
			for _, item := range []struct {
				opts         *FollowupOptions
				device, peer string
			}{{aData, aID, bID}, {bData, bID, aID}} {
				if role, enabled, disabled, err := item.opts.Defaults.State(t.Context(), item.device, item.peer); err != nil || role != "" || enabled || disabled {
					t.Fatal("ineligible pairing entered the default Follow-up scope")
				}
			}
		})
	}
}

func TestFollowupSyncDefaultPreservesLegacyAndExistingChoices(t *testing.T) {
	for _, fixture := range []struct {
		name string
		want string
	}{{"older peer", "unsupported"}, {"older peer with consent", "caught_up"},
		{"explicitly stopped", "disabled"}, {"existing coordinators disagree", "coordinator_conflict"}} {
		t.Run(fixture.name, func(t *testing.T) {
			sa, aData := defaultFollowupFixture(t, false)
			sb, bData := defaultFollowupFixture(t, true)
			ap, bp := testHistory("fixture A"), testHistory("fixture B")
			ap.progress, bp.progress = "caught_up", "caught_up"
			aLegacy, bLegacy := *aData, *bData
			aLegacy.Defaults, bLegacy.Defaults = nil, nil
			a, b := ap.openWithDatasets(t, (&chatFixture{}).options(), nil, nil, &aLegacy, nil),
				bp.openWithDatasets(t, (&chatFixture{}).options(), nil, nil, &bLegacy, nil)
			pairDefaultFollowupFixtures(t, a, b)
			aID, bID := b.Status().Peers[0].ID, a.Status().Peers[0].ID
			a.Close()
			b.Close()
			switch fixture.name {
			case "older peer":
				bData = &bLegacy
			case "older peer with consent":
				bData = &bLegacy
				for _, link := range []struct {
					s            *store.Store
					device, peer string
				}{{sa, aID, bID}, {sb, bID, aID}} {
					if err := link.s.SetFollowupSync(t.Context(), link.device, link.peer, bID, true); err != nil {
						t.Fatal(err)
					}
				}
			case "explicitly stopped":
				if err := sb.SetFollowupSync(t.Context(), bID, aID, bID, true); err != nil {
					t.Fatal(err)
				}
				if err := sb.SetFollowupSync(t.Context(), bID, aID, "", false); err != nil {
					t.Fatal(err)
				}
			case "existing coordinators disagree":
				if err := sa.SetFollowupSync(t.Context(), aID, bID, aID, true); err != nil {
					t.Fatal(err)
				}
				if err := sb.SetFollowupSync(t.Context(), bID, aID, bID, true); err != nil {
					t.Fatal(err)
				}
				for _, s := range []*store.Store{sa, sb} {
					_, err := s.SaveInboxFollowup(t.Context(), store.GlobalProfile, store.InboxFollowup{
						InboxFollowupState: store.InboxFollowupState{Title: "Saved local history", Status: "open"}}, time.Now().UnixMilli(), "Fixture")
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			a, b = ap.openWithDatasets(t, (&chatFixture{}).options(), nil, nil, aData, nil),
				bp.openWithDatasets(t, (&chatFixture{}).options(), nil, nil, bData, nil)
			if err := a.Sync(bID); err != nil {
				t.Fatal(err)
			}
			await(t, func() bool { return a.Status().Peers[0].FollowupStatus == fixture.want })
			if !a.Status().Peers[0].Connected || a.Status().Peers[0].ReceivingHistory != "caught_up" {
				t.Fatal("unavailable default Follow-ups changed ordinary history behavior")
			}
			if fixture.name == "existing coordinators disagree" {
				if a.FollowupCoordinator(t.Context(), bID) != "local" || b.FollowupCoordinator(t.Context(), aID) != "local" {
					t.Fatal("automatic sync rewrote a committed coordinator")
				}
				for _, s := range []*store.Store{sa, sb} {
					rows, err := s.InboxFollowups(t.Context(), store.GlobalProfile, false, "", 0, 0, 4)
					if err != nil || len(rows) != 1 || rows[0].Title != "Saved local history" || rows[0].Revision != 1 {
						t.Fatal("incompatible coordinators changed an existing Follow-up history")
					}
				}
			} else if fixture.name == "older peer with consent" {
				if a.FollowupCoordinator(t.Context(), bID) != "peer" || b.FollowupCoordinator(t.Context(), aID) != "local" {
					t.Fatal("old transfer scope or its coordinator changed on upgrade")
				}
			} else if a.FollowupCoordinator(t.Context(), bID) != "" || b.FollowupCoordinator(t.Context(), aID) != "" {
				t.Fatal("default sync enabled an unqualified or explicitly stopped scope")
			}
		})
	}
}
