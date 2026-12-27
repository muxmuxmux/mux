package graph

import (
	"strings"
	"testing"
	"time"
)

// TestProfileSections: life events carry a text fact, and Keep in touch says the rhythm and when
// someone is due.
func TestProfileSections(t *testing.T) {
	f := newFixture(t)
	ana := f.person("Ana Novak", "engaged", "whatsapp/ana")
	f.msg("dm-ana", []string{"whatsapp/ana"}, "whatsapp/ana", "I just moved to Lisbon!", f.now.Add(-48*time.Hour))
	f.on()
	f.scan()
	ev, err := f.g.PersonLifeEvents(f.ctx, ana)
	if err != nil || len(ev) != 1 || ev[0].Line != "Moved to Lisbon" {
		t.Fatalf("life events %+v %v", ev, err)
	}
	old := f.person("Old Friend", "engaged", "whatsapp/old")
	f.talk(old, weekly(f.now.AddDate(-1, -4, 0), 52), func(i int) bool { return i%2 == 0 })
	f.g.dropRhythm()
	k, err := f.g.PersonKeepInfo(f.ctx, old)
	if err != nil || !strings.HasPrefix(k.Rhythm, "You usually talk every week") || !k.Due || k.Key == "" {
		t.Fatalf("keep %+v %v", k, err)
	}
	if err = f.g.Act(f.ctx, k.Key, ActSnooze, 0); err != nil {
		t.Fatal(err)
	}
	if k, _ = f.g.PersonKeepInfo(f.ctx, old); k.Due {
		t.Fatal("snoozed but still due")
	}
}

// TestLabelsKeepNonASCIIFirstLetters: a card's own label for a date or an address is capitalised
// by its first letter, not its first byte.
func TestLabelsKeepNonASCIIFirstLetters(t *testing.T) {
	f := newFixture(t)
	alice := f.person("Alice Example", "card", "androidcontacts/device/a")
	f.on()
	f.ingest(ContactCard{NativeID: "device/a",
		Events:    []CardEvent{{Type: "other", Label: "čajovňa", Date: "2016-11-23"}},
		Addresses: []CardAddress{{Label: "Škola", Formatted: "1 Example Street, Lisbon, Portugal", City: "Lisbon", Country: "Portugal"}}})
	cards := f.cards(KindAnniversary)
	if len(cards) != 1 || cards[0].Line != "Čajovňa · 10 years" {
		t.Fatalf("anniversary cards %+v", cards)
	}
	facts, err := f.g.PersonFacts(f.ctx, alice)
	if err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, fact := range facts {
		labels[fact.Label] = true
	}
	if !labels["Čajovňa"] || !labels["Škola"] {
		t.Fatalf("fact labels %v", labels)
	}
}
