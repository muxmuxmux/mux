package people

import (
	"testing"

	"most/core/store"
)

// A link on a contact card that names a live identity's canonical key suggests the merge, for every
// network in the identifier table, and never joins them on its own: a card is text.
func TestContactCardLinkSuggestsEachNetwork(t *testing.T) {
	cases := []struct {
		network, nativeID, handle, link, label string
	}{
		{"linkedin", "ACoAAErin1", "erin-example", "https://www.linkedin.com/in/erin-example/", "LinkedIn"},
		{"instagram", "178001", "erin.example", "instagram.com/erin.example", "Instagram"},
		{"x", "44001", "erinexample", "https://x.com/ErinExample", "X"},
		{"github", "erin-example", "", "https://github.com/erin-example", "GitHub"},
		{"telegram", "5001", "erin_example", "https://t.me/erin_example", "Telegram"},
		{"messenger", "100001", "erin.example", "https://www.facebook.com/erin.example", "Facebook"},
		{"matrix", "@erin:example.org", "", "https://matrix.to/#/@erin:example.org", "Matrix"},
		{"xmpp", "erin@example.org", "", "xmpp:erin@example.org", "XMPP"},
	}
	for _, tc := range cases {
		t.Run(tc.network, func(t *testing.T) {
			f := newFixture(t)
			card := f.ident("androidcontacts", "device/erin", "Erin Card")
			if err := f.s.SetIdentityExtraField(f.ctx, card, store.DeviceContactDetailsField,
				[]store.ContactDetailValue{{Kind: "website", Value: tc.link}}); err != nil {
				t.Fatal(err)
			}
			// A different display name: only the link connects them.
			live := f.chatIdent(tc.network+":me", tc.network, tc.nativeID, "Someone Else")
			if tc.network == "github" {
				// A GitHub person is known through a shared issue or pull request (github.md).
				if err := f.s.AddIdentitySource(f.ctx, live, "github:me", store.OriginDirectory, "discussion", 0); err != nil {
					t.Fatal(err)
				}
			}
			if tc.handle != "" {
				if err := f.s.SetIdentityHandle(f.ctx, live, tc.handle); err != nil {
					t.Fatal(err)
				}
			}
			f.recompute()
			if f.personOf(card) == f.personOf(live) {
				t.Fatal("a contact card's link joined the identities on its own")
			}
			var reason string
			pa, pb := f.personOf(card), f.personOf(live)
			for _, s := range f.e.Suggestions() {
				if s.PersonIDs == [2]int64{pa, pb} || s.PersonIDs == [2]int64{pb, pa} {
					reason = s.Reason
				}
			}
			if want := tc.label + " profile on their contact card"; reason != want {
				t.Errorf("reason = %q, want %q", reason, want)
			}
		})
	}
}

// A card link that names nobody, or another network's page, suggests nothing.
func TestContactCardUnrelatedLinkSuggestsNothing(t *testing.T) {
	f := newFixture(t)
	card := f.ident("androidcontacts", "device/erin", "Erin Card")
	_ = f.s.SetIdentityExtraField(f.ctx, card, store.DeviceContactDetailsField,
		[]store.ContactDetailValue{{Kind: "website", Value: "https://example.com/erin"}, {Kind: "website", Value: "https://www.linkedin.com/company/example"}})
	live := f.chatIdent("linkedin:me", "linkedin", "ACoAAErin1", "Someone Else")
	_ = f.s.SetIdentityHandle(f.ctx, live, "erin-example")
	f.recompute()
	if f.suggested(card, live) {
		t.Error("an unrelated link suggested a merge")
	}
}
