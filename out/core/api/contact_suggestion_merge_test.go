package api

import (
	"encoding/json"
	"errors"
	"testing"

	"most/core/people"
	"most/core/store"
)

func TestConfirmReviewedContactMergeRequiresActiveFullContactScope(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	selected := []*people.PersonSummary{{ID: 200, Identities: []*people.IdentityInfo{
		{ID: 201, Network: "telegram", Sources: []*store.IdentitySource{{AccountID: "telegram:fixture", Origin: store.OriginChat}}},
		{ID: 202, Network: "signal", Sources: []*store.IdentitySource{{AccountID: "signal:fixture", Origin: store.OriginChat}}},
	}}}
	if err := c.checkContactMergeScope(ctx, store.EverythingProfile, selected); err != nil {
		t.Fatalf("All scope without custom profiles: %v", err)
	}
	for _, account := range []*store.Account{
		{ID: "telegram:fixture", Kind: "chat", Network: "telegram"},
		{ID: "signal:fixture", Kind: "chat", Network: "signal"},
	} {
		if err := c.Store.UpsertAccount(ctx, account); err != nil {
			t.Fatal(err)
		}
	}
	work, err := c.Store.CreateProfile(ctx, "Fixture profile", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SetAccountMember(ctx, work.ID, "telegram:fixture", true); err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SetPref(ctx, "", "profile.active", work.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.checkContactMergeScope(ctx, store.EverythingProfile, selected); !errors.Is(err, people.ErrSuggestionChanged) {
		t.Fatalf("inactive All scope should be declined: %v", err)
	}
	if err := c.checkContactMergeScope(ctx, work.ID, selected); !errors.Is(err, people.ErrContactMergeOutsideProfile) {
		t.Fatalf("active profile with a hidden identity should be declined: %v", err)
	}
	if err := c.Store.SetAccountMember(ctx, work.ID, "signal:fixture", true); err != nil {
		t.Fatal(err)
	}
	if err := c.checkContactMergeScope(ctx, work.ID, selected); err != nil {
		t.Fatalf("active profile with all identities: %v", err)
	}
}

func TestContactSuggestionsKeepDisplayAndMergeInTheSameProfile(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	work, err := c.Store.CreateProfile(ctx, "Fixture work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := c.Store.CreateProfile(ctx, "Fixture other", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Store.SetPref(ctx, "", "profile.active", work.ID); err != nil {
		t.Fatal(err)
	}

	var identities []int64
	for i, network := range []string{"telegram", "whatsapp", "signal"} {
		account := network + ":fixture"
		if err = c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: network}); err != nil {
			t.Fatal(err)
		}
		profile := work.ID
		if i == 2 {
			profile = other.ID
		}
		if err = c.Store.SetAccountMember(ctx, profile, account, true); err != nil {
			t.Fatal(err)
		}
		identity, _, err := c.Store.EnsureIdentity(ctx, network, "fixture-contact", "")
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Store.SetIdentityName(ctx, identity, "Avery Example"); err != nil {
			t.Fatal(err)
		}
		if err = c.Store.AddIdentitySource(ctx, identity, account, store.OriginChat, "", 0); err != nil {
			t.Fatal(err)
		}
		conv, _, err := c.Store.EnsureConversation(ctx, "fixture-"+network, account, "dm")
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Store.AddConversationIdentity(ctx, conv, identity); err != nil {
			t.Fatal(err)
		}
		identities = append(identities, identity)
	}
	if _, err = c.people.Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	clusters := func(profile string) []*people.ClusterView {
		t.Helper()
		var result []*people.ClusterView
		if err := json.Unmarshal(call(t, c, "people.clusters", map[string]any{"profile_id": profile}), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	all := clusters(store.EverythingProfile)
	if len(all) != 1 || len(all[0].Persons) != 3 {
		t.Fatal("the deliberate All view should include the three matches")
	}
	inScope := clusters(work.ID)
	if len(inScope) != 1 || len(inScope[0].Persons) != 2 {
		t.Fatal("the scoped card should omit the contact from the other account")
	}
	selected := inScope[0].Persons
	params := mergeParams{
		ProfileID: work.ID, PersonIDs: []int64{selected[0].ID, selected[1].ID},
		ExpectedIdentities: map[int64][]int64{}, ExpectedRefs: map[int64]people.Ref{},
	}
	for _, person := range selected {
		if len(person.Identities) != 1 || person.Identities[0].ID == identities[2] {
			t.Fatal("the scoped card includes an unrelated identity")
		}
		identity := person.Identities[0]
		params.ExpectedIdentities[person.ID] = []int64{identity.ID}
		params.ExpectedRefs[identity.ID] = people.Ref{Network: identity.Network, NativeID: identity.NativeID}
	}
	// Move a selected person's conversation out of the profile after the card was read.
	if err := c.Store.AssignThread(ctx, store.PersonThreadID(selected[0].ID), other.ID); err != nil {
		t.Fatal(err)
	}
	if len(clusters(work.ID)) != 0 {
		t.Fatal("the card should disappear even when the moved contact's account is still included")
	}
	raw, err := json.Marshal(map[string]any{"method": "people.cluster_review_merge", "params": params})
	if err != nil {
		t.Fatal(err)
	}
	var denial Response
	if err := json.Unmarshal(c.Call(raw), &denial); err != nil || denial.OK || denial.ErrorCode != "contacts_outside_profile" {
		t.Fatalf("stale selection should be rejected without a merge: %v, %v", denial.ErrorCode, err)
	}
	if ops, err := c.people.Ops(ctx); err != nil || len(ops) != 0 {
		t.Fatalf("stale selection wrote a merge operation: %v, %v", len(ops), err)
	}
	if err := c.Store.AssignThread(ctx, store.PersonThreadID(selected[0].ID), ""); err != nil {
		t.Fatal(err)
	}
	var merged people.ClusterMergeReview
	if err := json.Unmarshal(call(t, c, "people.cluster_review_merge", params), &merged); err != nil || len(merged.Undo) != 1 {
		t.Fatalf("the fully visible selection should merge once: %v", err)
	}
	if len(clusters(work.ID)) != 0 || len(clusters(other.ID)) != 0 {
		t.Fatal("a refresh should keep the reviewed pair off the active profile's cards")
	}
}
