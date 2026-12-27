package graph

import (
	"testing"
	"time"

	"most/core/store"
)

// People hidden or blocked in mux are left out of Graph like people hidden from Graph, but are not
// listed under Graph's own hidden people (people.md "Hide", graph.md "The user's word").
func TestMuxMarksHideFromGraph(t *testing.T) {
	for _, mark := range []string{store.MarkHidden, store.MarkBlocked} {
		t.Run(mark, func(t *testing.T) {
			f := newFixture(t)
			alice := f.person("Alice", "card", "androidcontacts/device/a")
			f.on()
			f.ingest(birthdayCard("a", "1988-11-25"))
			if n := len(f.cards(KindBirthday)); n != 1 {
				t.Fatalf("%d cards before the mark", n)
			}
			if err := f.st.MarkPerson(f.ctx, alice, mark); err != nil {
				t.Fatal(err)
			}
			if n := len(f.cards(KindBirthday)); n != 0 {
				t.Fatal("marked person still has a card")
			}
			if hidden, err := f.g.HiddenPeople(f.ctx); err != nil || len(hidden) != 0 {
				t.Fatalf("Graph's hidden list = %+v, %v", hidden, err)
			}
			if err := f.st.UnmarkPerson(f.ctx, alice, mark); err != nil {
				t.Fatal(err)
			}
			if n := len(f.cards(KindBirthday)); n != 1 {
				t.Fatal("undoing the mark did not bring the card back")
			}
		})
	}
}

func TestForgetIdentitiesDeletesClaims(t *testing.T) {
	f := newFixture(t)
	f.person("Alice", "card", "androidcontacts/device/a")
	f.on()
	f.ingest(birthdayCard("a", "1988-11-25"))
	if f.count(`SELECT COUNT(*) FROM g_entity WHERE type = 'identity' AND key = 'androidcontacts/device/a'`) != 1 {
		t.Fatal("no entity to forget")
	}
	if err := f.g.ForgetIdentities(f.ctx, []string{"androidcontacts/device/a"}); err != nil {
		t.Fatal(err)
	}
	if n := f.count(`SELECT COUNT(*) FROM g_entity WHERE type = 'identity' AND key = 'androidcontacts/device/a'`); n != 0 {
		t.Fatalf("entity left: %d", n)
	}
	if n := len(f.cards(KindBirthday)); n != 0 {
		t.Fatal("forgotten identity still has a card")
	}
}

// TestForgetIdentitiesDeletesObservations: Forget takes the observations only that person is in,
// with a claim or without, keeps those that others are in too, and lets the person be learned again.
func TestForgetIdentitiesDeletesObservations(t *testing.T) {
	f := newFixture(t)
	f.person("Alice", "card", "androidcontacts/device/a", "whatsapp/alice", "email/alice@example.com")
	f.person("Bob", "card", "androidcontacts/device/b", "whatsapp/bob", "email/bob@example.com")
	day := f.now.Add(-48 * time.Hour)
	f.msg("dm-alice", []string{"whatsapp/alice"}, "whatsapp/alice", "I just moved to Lisbon", day)
	f.msg("dm-bob", []string{"whatsapp/bob"}, "whatsapp/bob", "I just moved to Vienna", day)
	f.on()
	f.scan()
	f.ingest(birthdayCard("a", "1988-11-25"), birthdayCard("b", "1988-11-26"))
	if _, err := f.g.storeFeed(f.ctx, "https://example.com/cal.ics", "example.com", []icsEvent{{UID: "club", Title: "Reading club",
		Start: f.now.Add(24 * time.Hour).UnixMilli(), Attendees: []string{"alice@example.com", "bob@example.com"}}}); err != nil {
		t.Fatal(err)
	}
	story := func(identity string) InstagramStory {
		return InstagramStory{Author: identity, Identity: identity, Story: Story{Key: "ig:" + identity, TS: f.now.UnixMilli(),
			Expire: f.now.Add(time.Hour).UnixMilli(), Text: "Note"}}
	}
	if err := f.g.SaveInstagramStories(f.ctx, "instagram:1", []InstagramStory{story("101"), story("102")}, true); err != nil {
		t.Fatal(err)
	}
	if n := f.count(`SELECT COUNT(*) FROM g_observation`); n != 7 {
		t.Fatalf("%d observations before", n)
	}
	if err := f.g.ForgetIdentities(f.ctx, []string{"androidcontacts/device/a", "whatsapp/alice", "email/alice@example.com",
		"instagram/101"}); err != nil {
		t.Fatal(err)
	}
	if n := f.count(`SELECT COUNT(*) FROM g_observation`); n != 4 {
		t.Fatalf("%d observations left, want Bob's card, message and story and the shared event", n)
	}
	if n := f.count(`SELECT COUNT(*) FROM g_observation WHERE source_ref = 'androidcontacts/device/a' OR raw LIKE '%Lisbon%' OR source_ref = 'ig:101'`); n != 0 {
		t.Fatalf("%d of the forgotten person's observations left", n)
	}
	cards := f.cards(KindEvent)
	if len(cards) != 1 || len(cards[0].People) != 1 || cards[0].People[0].Name != "Bob" {
		t.Fatalf("the shared event %+v", cards)
	}
	if n := len(f.cards(KindBirthday)); n != 1 {
		t.Fatalf("%d birthdays left", n)
	}
	// They come back with the same card.
	f.ingest(birthdayCard("a", "1988-11-25"), birthdayCard("b", "1988-11-26"))
	if n := len(f.cards(KindBirthday)); n != 2 {
		t.Fatalf("%d birthdays once they are back", n)
	}
}
