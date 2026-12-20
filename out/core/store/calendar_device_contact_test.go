package store

import (
	"context"
	"slices"
	"testing"
)

func TestSeedCalendarDeviceContactPreservesOtherCardsAndRefusesStaleResults(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	const network = "androidcontacts"
	const calendar = "androidcalendar:fixture"
	const email = "guest@example.com"
	const alias = "guest+alias@example.com"
	const interruptedEmail = "interrupted@example.com"
	const privateEmail = "private@example.com"
	const start int64 = 1_800_000_000_000
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.UpsertAccount(ctx, &Account{ID: network + ":device", Network: network, Kind: "contacts"}))
	_, err := s.SetAccountState(ctx, network+":device", "CONNECTED", "", "Synced contacts", "")
	must(err)
	must(s.UpsertAccount(ctx, &Account{ID: calendar, Network: "androidcalendar", Kind: "calendar"}))
	series, _, err := s.EnsureConversation(ctx, "fixture-series", calendar, ConversationKindEvent)
	must(err)
	item := &Item{
		AccountID: calendar, ConversationID: series, Kind: "event", NativeID: "fixture-week", TS: start,
		Payload: []byte(`{"attendees":[{"email":"guest@example.com"},{"email":"guest+alias@example.com"},{"email":"private@example.com"},{"email":"interrupted@example.com"},{"email":"resource@example.com","role":"resource"}]}`),
	}
	_, err = s.InsertItem(ctx, item, false)
	must(err)

	oldID, _, err := s.EnsureIdentity(ctx, network, "device/old", "")
	must(err)
	must(s.SetIdentityName(ctx, oldID, "Existing contact"))
	must(s.AddIdentityKey(ctx, oldID, "phone", "+16135550109"))

	stubID, _, err := s.EnsureIdentity(ctx, "email", email, "")
	must(err)
	must(s.AddIdentityKey(ctx, stubID, "email", email))
	stubID, _, err = s.EnsureIdentity(ctx, "email", privateEmail, "")
	must(err)
	must(s.AddIdentityKey(ctx, stubID, "email", privateEmail))
	_, err = s.DB.ExecContext(ctx,
		`INSERT INTO most_person_mark (network, native_id, mark, ts) VALUES ('email', ?, 'hidden', 0)`, privateEmail)
	must(err)

	card := CalendarDeviceContact{
		Profile: GlobalProfile, NativeID: "device/new", Name: "Guest contact",
		Email: email, Avatar: "mxc://most.local/photo", At: start,
		Occurrence: CalendarOccurrenceRef{ConversationID: series, ItemID: item.ID, Start: start},
	}
	seed := func(candidate CalendarDeviceContact, related func(string) bool, active func() bool) int64 {
		t.Helper()
		id, err := s.SeedCalendarDeviceContact(ctx, candidate, related, active)
		must(err)
		return id
	}
	alwaysActive := func() bool { return true }
	match := func(v string) bool { return v == email }
	for _, test := range []struct {
		name  string
		alter func(*CalendarDeviceContact)
	}{
		{"wrong active profile", func(c *CalendarDeviceContact) { c.Profile = EverythingProfile }},
		{"wrong occurrence", func(c *CalendarDeviceContact) { c.Occurrence.Start-- }},
		{"zero item ID", func(c *CalendarDeviceContact) { c.Occurrence.ItemID = 0 }},
		{"unreached occurrence", func(c *CalendarDeviceContact) { c.At-- }},
		{"arbitrary address", func(c *CalendarDeviceContact) { c.Email = "other@example.com" }},
		{"resource address", func(c *CalendarDeviceContact) { c.Email = "resource@example.com" }},
		{"hidden guest", func(c *CalendarDeviceContact) { c.Email = privateEmail }},
		{"existing card", func(c *CalendarDeviceContact) { c.NativeID = "device/old" }},
	} {
		input := card
		test.alter(&input)
		if seed(input, func(value string) bool { return value == input.Email }, alwaysActive) != 0 {
			t.Fatalf("%s: ineligible result was stored", test.name)
		}
	}
	if installed := seed(card, match, alwaysActive); installed <= 0 {
		t.Fatal("the eligible exact native contact was not stored")
	}
	if seed(card, match, alwaysActive) != 0 {
		t.Fatal("a targeted result overwrote an existing card")
	}
	before, err := s.GetIdentity(ctx, oldID)
	must(err)
	keys, err := s.IdentityKeys(ctx, oldID)
	must(err)
	if before == nil || before.DisplayName != "Existing contact" || !slices.Contains(keys, [2]string{"phone", "+16135550109"}) {
		t.Fatal("the targeted insert removed existing contact data")
	}

	aliased := card
	aliased.NativeID, aliased.Email = "device/aliased", alias
	if seed(aliased, func(value string) bool { return value == alias || value == email }, alwaysActive) != 0 {
		t.Fatal("another card was created through an ambiguous alias")
	}
	interrupted := card
	interrupted.NativeID, interrupted.Email = "device/interrupted", interruptedEmail
	calls := 0
	if seed(interrupted, func(v string) bool { return v == interruptedEmail }, func() bool {
		calls++
		return calls == 1
	}) != 0 || calls != 2 {
		t.Fatal("a result that lost its active page while staging was committed")
	}
	cards, err := s.IdentitiesWithPrefix(ctx, network, "device/")
	must(err)
	if len(cards) != 2 {
		t.Fatalf("cards = %d; expected the original card and one new card", len(cards))
	}
}

func TestCalendarDeviceGuestEvidenceRejectsCancelledOrRemovedGuests(t *testing.T) {
	const guest = "guest@example.com"
	for _, payload := range []string{
		`{"attendees":[{"email":"guest@example.com"}],"cancelled":true}`,
		`{"attendees":[{"email":"another@example.com"}]}`,
		`{"organizer":{"email":"guest@example.com","role":"resource"}}`,
	} {
		if calendarOccurrenceHasGuest([]byte(payload), guest) {
			t.Fatal("a cancelled, removed or resource guest qualified")
		}
	}
	if !calendarOccurrenceHasGuest([]byte(`{"organizer":{"email":"GUEST@example.com"}}`), guest) {
		t.Fatal("exact organizer email was not eligible")
	}
}
