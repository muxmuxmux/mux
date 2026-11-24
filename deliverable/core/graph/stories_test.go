package graph

import (
	"encoding/json"
	"testing"
	"time"

	"most/core/store"
)

// TestStoriesAndStatuses: a WhatsApp status (photo and text) of the last day and a Telegram story
// show for their person, with rings; an old status, the user's own and an expired story do not.
func TestStoriesAndStatuses(t *testing.T) {
	f := newFixture(t)
	ana := f.person("Ana", "engaged", "whatsapp/ana", "telegram/42")
	_ = f.st.UpsertAccount(f.ctx, &store.Account{ID: "whatsapp:1", Kind: "chat", Network: "whatsapp"})
	cid, _, _ := f.st.EnsureConversation(f.ctx, "!status@broadcast:wa", "whatsapp:1", "group")
	sender, _, _ := f.st.EnsureIdentity(f.ctx, "whatsapp", "ana", "")
	add := func(native, msgtype, body, blob string, ts time.Time, mine bool) {
		b, _ := json.Marshal(map[string]any{"msgtype": msgtype, "body": body, "info": map[string]string{"mimetype": "image/jpeg"}})
		it := &store.Item{AccountID: "whatsapp:1", ConversationID: cid, Kind: "message", NativeID: native, TS: ts.UnixMilli(),
			Summary: body, Payload: b, BlobRef: blob, FromMe: mine}
		if !mine {
			it.SenderIdentityID = &sender
		}
		if _, err := f.st.InsertItem(f.ctx, it, false); err != nil {
			t.Fatal(err)
		}
	}
	add("$s1", "m.image", "IMG-1.jpg", "abc123", f.now.Add(-2*time.Hour), false)
	add("$s2", "m.text", "Off to the mountains", "", f.now.Add(-time.Hour), false)
	add("$s0", "m.text", "Old", "", f.now.Add(-30*time.Hour), false)
	add("$s3", "m.text", "Mine", "", f.now.Add(-time.Hour), true)
	f.on()
	if _, err := f.g.IngestTelegramStories(f.ctx, "telegram:1", []TelegramStoryIn{
		{UserID: 42, AccessHash: 7, StoryID: 5, Date: f.now.Add(-30 * time.Minute).UnixMilli(), Expire: f.now.Add(10 * time.Hour).UnixMilli(),
			Caption: "Lisbon!", Mime: "video/mp4", BlobRef: "vid1"},
		{UserID: 42, StoryID: 4, Date: f.now.Add(-25 * time.Hour).UnixMilli(), Expire: f.now.Add(-time.Hour).UnixMilli(), Mime: "image/jpeg", BlobRef: "x"},
	}); err != nil {
		t.Fatal(err)
	}
	st, err := f.g.PersonStories(f.ctx, ana)
	if err != nil {
		t.Fatal(err)
	}
	if len(st) != 3 || st[0].Kind != "image" || st[0].BlobRef != "abc123" || st[0].Text != "" || st[1].Text != "Off to the mountains" ||
		st[2].Kind != "video" || st[2].Network != "telegram" || st[2].Text != "Lisbon!" {
		t.Fatalf("stories %+v", st)
	}
	rings, _ := f.g.StoryPeople(f.ctx)
	if rings[ana] == 0 {
		t.Fatalf("rings %+v", rings)
	}
	tg, err := f.g.SeenTargetOf(f.ctx, st[2].Key)
	if err != nil || tg.UserID != 42 || tg.AccessHash != 7 || tg.StoryID != 5 || tg.AccountID != "telegram:1" {
		t.Fatalf("seen target %+v %v", tg, err)
	}
	if wa, _ := f.g.SeenTargetOf(f.ctx, st[0].Key); wa.ItemNativeID != "$s1" {
		t.Fatalf("wa target %+v", wa)
	}
	// The next poll without the story drops it.
	_, _ = f.g.IngestTelegramStories(f.ctx, "telegram:1", nil)
	if st, _ = f.g.PersonStories(f.ctx, ana); len(st) != 2 {
		t.Fatalf("after poll %+v", st)
	}
	_ = f.g.SetSourceOn(f.ctx, SourceStatus, false)
	if st, _ = f.g.PersonStories(f.ctx, ana); len(st) != 0 {
		t.Fatal("statuses while the source is off")
	}
}

// TestTelegramBirthdays: a Telegram birthday reaches the birthday card and the notification.
func TestTelegramBirthdays(t *testing.T) {
	f := newFixture(t)
	ben := f.person("Ben", "engaged", "telegram/7")
	f.on()
	if _, err := f.g.IngestTelegramBirthdays(f.ctx, "telegram:1", []TelegramBirthdayIn{{UserID: 7, Day: 23, Month: 11, Year: 1990}}); err != nil {
		t.Fatal(err)
	}
	cards := f.cards(KindBirthday)
	if len(cards) != 1 || cards[0].Person.ID != ben || cards[0].Line != "Birthday · turns 36" {
		t.Fatalf("cards %+v", cards)
	}
	f.now = time.Date(2026, 11, 23, 9, 30, 0, 0, f.loc)
	n, _ := f.g.DueBirthdays(f.ctx)
	if len(n) != 1 || n[0].PersonID != ben || n[0].Kind != KindBirthday {
		t.Fatalf("notices %+v", n)
	}
}

// TestMapBands: people grouped by country, region, city and person.
func TestMapBands(t *testing.T) {
	f := newFixture(t)
	f.person("A", "card", "androidcontacts/device/a")
	f.person("B", "card", "androidcontacts/device/b")
	f.person("C", "card", "androidcontacts/device/c")
	f.person("D", "card", "androidcontacts/device/d")
	f.on()
	f.ingest(ContactCard{NativeID: "device/a", Addresses: []CardAddress{{City: "Bratislava", Country: "Slovakia"}}},
		ContactCard{NativeID: "device/b", Addresses: []CardAddress{{City: "Košice", Country: "Slovakia"}}},
		ContactCard{NativeID: "device/c", Addresses: []CardAddress{{City: "Bratislava", Country: "SK"}}},
		ContactCard{NativeID: "device/d", Addresses: []CardAddress{{City: "Nowhereville Xyz", Country: "Atlantis"}}})
	m, err := f.g.Map(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if c := m.Bands[BandCountry]; len(c) != 1 || c[0].Count != 3 || c[0].Label != "Slovakia" {
		t.Fatalf("countries %+v", c)
	}
	if c := m.Bands[BandRegion]; len(c) != 2 {
		t.Fatalf("regions %+v", c)
	}
	if c := m.Bands[BandCity]; len(c) != 2 || c[0].Label != "Bratislava" || c[0].Count != 2 {
		t.Fatalf("cities %+v", c)
	}
	if c := m.Bands[BandPerson]; len(c) != 3 {
		t.Fatalf("persons %+v", c)
	}
	if len(m.Unplaced) != 1 || m.Unplaced[0].Name != "D" {
		t.Fatalf("unplaced %+v", m.Unplaced)
	}
	if p, ok := SearchMap("Portugal"); !ok || p.Zoom != 4 || p.Country != "PT" {
		t.Fatalf("search country %+v", p)
	}
	if p, ok := SearchMap("Lisboa"); !ok || p.Name != "Lisbon" || p.Zoom != 9 {
		t.Fatalf("search city %+v", p)
	}
}
