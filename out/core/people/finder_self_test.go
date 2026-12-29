package people

import (
	"testing"

	"most/core/store"
)

func TestAppleFinderMyProfileUsesExactOwnershipAndKeepsRemoval(t *testing.T) {
	f := newFixture(t)
	const email = "person@example.com"
	const mail = "gmail:fixture-self"
	const apple = "applefindmy:provider:mine"
	const family = "applefindmy:provider:family"
	const laptop = "provider-fixture-laptop"
	owner := f.ident("gmail", email, "Alice Example", "email:"+email)
	contact := f.ident("androidcontacts", "fixture-bob", "Bob Example")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(f.s.UpsertAccount(f.ctx, &store.Account{
		ID: mail, Network: "gmail", Kind: "email", LoginID: email, State: "CONNECTED",
	}))
	for _, account := range []string{apple, family} {
		check(f.s.UpsertAccount(f.ctx, &store.Account{
			ID: account, Network: store.AppleFindMyNetwork, Kind: store.FinderAccountKind,
			LoginID: account, RemoteName: email, State: "CONNECTED",
		}))
	}
	save := func(account, id, relationship string) *store.FinderDevice {
		t.Helper()
		device, err := f.s.ObserveFinderDevice(f.ctx, store.FinderDevice{
			AccountID: account, Provider: store.AppleFindMyNetwork, DeviceID: id, Name: "Laptop",
			FinderObservation: store.FinderObservation{Relationship: relationship},
		})
		check(err)
		return device
	}
	owned := save(apple, laptop, "owned")
	shared := save(family, laptop, "family_shared")
	unknown := save(apple, "provider-fixture-unknown", "")
	f.recompute()
	_, _, err := f.e.Merge(f.ctx, []int64{f.personOf(contact), f.personOf(owned.IdentityID)}, nil)
	check(err)
	if f.personOf(owned.IdentityID) != f.personOf(contact) {
		t.Fatal("fixture did not save the manual contact link")
	}
	check(f.s.SetSourceStateJSON(f.ctx, apple, store.AppleFinderOwnedDevicesState, []string{laptop, unknown.DeviceID}))
	check(f.s.SetSourceStateJSON(f.ctx, family, store.AppleFinderOwnedDevicesState, []string{laptop}))
	f.recompute()
	self := f.personOf(owner)
	if f.personOf(owned.IdentityID) != self || f.personOf(shared.IdentityID) == self ||
		f.personOf(unknown.IdentityID) == self || f.personOf(contact) == self ||
		owned.ConversationID == shared.ConversationID || f.person(self).DisplayName != "Alice Example" {
		t.Fatal("ownership was inferred outside the exact account device or changed the self profile name")
	}
	rows, err := f.s.FinderDevices(f.ctx, apple, owned.ConversationID, 0)
	check(err)
	if len(rows) != 1 || !rows[0].InMyProfile || rows[0].IdentityID != owned.IdentityID {
		t.Fatal("the exact owned channel did not retain its ID and My profile evidence")
	}
	channel, err := f.s.GetConversation(f.ctx, owned.ConversationID)
	check(err)
	if channel == nil || channel.ThreadPersonID == nil || *channel.ThreadPersonID != self || channel.AccountID != apple {
		t.Fatal("the device channel did not join My profile on its exact account")
	}
	addresses, err := f.e.SelfAddresses(f.ctx)
	check(err)
	removable := false
	for _, address := range addresses {
		if address.IdentityID == owned.IdentityID {
			removable = address.FinderDevice && address.Marked && !address.Account
		}
	}
	if !removable {
		t.Fatal("the automatically grouped device is missing its Remove action")
	}
	_, err = f.e.UnmarkSelf(f.ctx, []int64{owned.IdentityID})
	check(err)
	save(apple, laptop, "owned")
	check(f.s.SetSourceStateJSON(f.ctx, apple, store.AppleFinderOwnedDevicesState, []string{laptop}))
	f.recompute()
	rows, err = f.s.FinderDevices(f.ctx, apple, owned.ConversationID, 0)
	check(err)
	if len(rows) != 1 || rows[0].InMyProfile || f.personOf(owned.IdentityID) != f.personOf(contact) ||
		f.personOf(owned.IdentityID) == f.personOf(owner) {
		t.Fatal("removal did not survive refresh and restore the saved link")
	}
}

func TestAppleFinderMyProfileRequiresEmailAndEveryAccountProfile(t *testing.T) {
	f := newFixture(t)
	const email = "alice@example.com"
	const mail = "gmail:fixture-self"
	const apple = "applefindmy:provider:mine"
	const laptop = "provider-fixture-laptop"
	owner := f.ident("gmail", email, "Alice Example", "email:"+email)
	f.ident("androidcontacts", "fixture-alias", "Ali Example", "email:alice+device@example.com")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(f.s.UpsertAccount(f.ctx, &store.Account{
		ID: mail, Network: "gmail", Kind: "email", LoginID: email, State: "CONNECTED",
	}))
	account := &store.Account{
		ID: apple, Network: store.AppleFindMyNetwork, Kind: store.FinderAccountKind, LoginID: apple,
		RemoteName: "alice+device@example.com", State: "CONNECTED",
	}
	check(f.s.UpsertAccount(f.ctx, account))
	device, err := f.s.ObserveFinderDevice(f.ctx, store.FinderDevice{
		AccountID: apple, Provider: store.AppleFindMyNetwork, DeviceID: laptop, Name: "Laptop",
		FinderObservation: store.FinderObservation{Relationship: "owned"},
	})
	check(err)
	check(f.s.SetSourceStateJSON(f.ctx, apple, store.AppleFinderOwnedDevicesState, []string{laptop}))
	assertSelf := func(want bool) {
		t.Helper()
		f.recompute()
		if got := f.personOf(device.IdentityID) == f.personOf(owner); got != want {
			t.Fatalf("device joined My profile = %v, want %v", got, want)
		}
	}
	assertSelf(false)
	account.RemoteName = "Alice@Example.com"
	check(f.s.UpsertAccount(f.ctx, account))
	assertSelf(true)
	work, err := f.s.CreateProfile(f.ctx, "Work", "", "")
	check(err)
	extra, err := f.s.CreateProfile(f.ctx, "Other", "", "")
	check(err)
	check(f.s.SetAccountMember(f.ctx, work.ID, apple, true))
	assertSelf(false)
	check(f.s.SetAccountMember(f.ctx, work.ID, mail, true))
	assertSelf(true)
	check(f.s.SetAccountMember(f.ctx, extra.ID, apple, true))
	assertSelf(false)
	check(f.s.SetAccountMember(f.ctx, extra.ID, mail, true))
	assertSelf(true)
	_, err = f.s.SetAccountState(f.ctx, apple, "BAD_CREDENTIALS", "", "", "")
	check(err)
	assertSelf(false)
}
