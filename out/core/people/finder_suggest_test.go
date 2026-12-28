package people

import (
	"testing"

	"most/core/store"
)

func TestAppleFinderSuggestionsRequireExactUniqueReviewedEvidence(t *testing.T) {
	const email = "alice+devices@example.com"
	const accountID = "applefindmy:provider:fixture-owner"
	fixture := newFixture(t)
	owner := fixture.ident("androidcontacts", "fixture-contact", "Alice Example", "email:"+email)
	if err := fixture.s.UpsertAccount(fixture.ctx, &store.Account{
		ID: accountID, LoginID: accountID, Network: store.AppleFindMyNetwork,
		Kind: store.FinderAccountKind, State: "CONNECTED", RemoteName: email,
	}); err != nil {
		t.Fatal(err)
	}
	save := func(id, label, relationship string) int64 {
		t.Helper()
		device, err := fixture.s.ObserveFinderDevice(fixture.ctx, store.FinderDevice{
			AccountID: accountID, Provider: store.AppleFindMyNetwork, DeviceID: id, Name: label,
			FinderObservation: store.FinderObservation{Relationship: relationship},
		})
		if err != nil {
			t.Fatal(err)
		}
		return device.IdentityID
	}
	laptop := save("provider-laptop", "Laptop", "owned")
	unconfirmed := save("provider-unconfirmed", "Alice Example", "")
	fixture.recompute()
	if fixture.suggested(laptop, owner) || fixture.suggested(unconfirmed, owner) {
		t.Fatal("a label or old device record supplied ownership evidence")
	}

	if err := fixture.s.SetSourceStateJSON(fixture.ctx, accountID, store.AppleFinderOwnedDevicesState,
		[]string{"provider-laptop"}); err != nil {
		t.Fatal(err)
	}
	fixture.recompute()
	if !fixture.suggested(laptop, owner) || fixture.suggested(unconfirmed, owner) ||
		fixture.personOf(laptop) == fixture.personOf(owner) {
		t.Fatal("expected a review-only suggestion for the verified device")
	}
	suggestions := fixture.e.Suggestions()
	if len(suggestions) != 1 || suggestions[0].Reason != "Apple Account email matches this contact" {
		t.Fatalf("unexpected suggestions: %+v", suggestions)
	}

	save("provider-laptop", "Laptop", "")
	fixture.recompute()
	if fixture.suggested(laptop, owner) {
		t.Fatal("a stale roster inventory cannot establish ownership of an unverified observation")
	}
	save("provider-laptop", "Laptop", "owned")
	duplicate := save("provider-duplicate", "Laptop", "owned")
	fixture.recompute()
	if fixture.suggested(laptop, owner) || fixture.suggested(duplicate, owner) ||
		fixture.personOf(laptop) == fixture.personOf(duplicate) {
		t.Fatal("same-name devices must stay distinct and should be reviewed through manual linking")
	}
}

func TestAppleFinderSuggestionsRejectAliasesSelfAndSharedContactEmail(t *testing.T) {
	const accountID = "applefindmy:provider:fixture-owner"
	for _, scenario := range []struct {
		name, address, contactEmail string
		own, shared                 bool
	}{
		{name: "email alias", address: "alice+device@example.com", contactEmail: "alice@example.com"},
		{name: "self email", address: "alice@example.com", contactEmail: "alice@example.com", own: true},
		{name: "two cards", address: "alice@example.com", contactEmail: "alice@example.com", shared: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newFixture(t)
			fixture.ident("androidcontacts", "fixture-alice", "Alice Example", "email:"+scenario.contactEmail)
			if scenario.shared {
				fixture.ident("maccontacts", "fixture-bob", "Bob Example", "email:"+scenario.contactEmail)
			}
			if scenario.own {
				if err := fixture.s.UpsertAccount(fixture.ctx, &store.Account{
					ID: "gmail:fixture-owner", Network: "gmail", Kind: "email", LoginID: scenario.address,
				}); err != nil {
					t.Fatal(err)
				}
			}
			if err := fixture.s.UpsertAccount(fixture.ctx, &store.Account{
				ID: accountID, LoginID: accountID, Network: store.AppleFindMyNetwork,
				Kind: store.FinderAccountKind, State: "CONNECTED", RemoteName: scenario.address,
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := fixture.s.ObserveFinderDevice(fixture.ctx, store.FinderDevice{
				AccountID: accountID, Provider: store.AppleFindMyNetwork, DeviceID: "provider-phone", Name: "iPhone",
				FinderObservation: store.FinderObservation{Relationship: "owned"},
			}); err != nil {
				t.Fatal(err)
			}
			if err := fixture.s.SetSourceStateJSON(fixture.ctx, accountID, store.AppleFinderOwnedDevicesState,
				[]string{"provider-phone"}); err != nil {
				t.Fatal(err)
			}
			fixture.recompute()
			for _, suggestion := range fixture.e.Suggestions() {
				if suggestion.Reason == "Apple Account email matches this contact" {
					t.Fatal("ineligible owner produced a device suggestion")
				}
			}
		})
	}
}
