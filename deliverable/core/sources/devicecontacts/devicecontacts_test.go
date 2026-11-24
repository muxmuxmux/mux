package devicecontacts

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"

	"most/core/people"
	"most/core/store"
)

type memBlobs map[string][]byte

func (m memBlobs) Put(data []byte) (string, error) {
	h := sha256.Sum256(data)
	k := hex.EncodeToString(h[:])
	m[k] = data
	return k, nil
}

func openStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "most.db")+"?_foreign_keys=on&_txlock=immediate&_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := store.New(db)
	if err = s.Upgrade(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}

func personOf(t *testing.T, s *store.Store, identity int64) int64 {
	t.Helper()
	var p int64
	if err := s.DB.QueryRow(`SELECT person_id FROM most_person_identity WHERE identity_id = ?`, identity).Scan(&p); err != nil {
		t.Fatal(err)
	}
	return p
}

// Phone contacts become cards that auto-merge by phone and email, drive name suggestions with a plain
// reason, and disappear when deleted on the phone (contacts.md "Phone contacts on Android").
func TestSync(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	people.SetDefaultRegion("")
	blobs := memBlobs{}
	o := Options{Network: "androidcontacts", Store: s, Blobs: blobs, AvatarURI: func(h string) string { return "mxc://most.local/" + h }}

	sms, _, _ := s.EnsureIdentity(ctx, "gmessages", "1.64", "")
	_ = s.SetIdentityName(ctx, sms, "(613) 555-0401")
	_ = s.AddIdentityKey(ctx, sms, "phone", "+16135550401")
	fb, _, _ := s.EnsureIdentity(ctx, "messenger", "100", "")
	_ = s.SetIdentityName(ctx, fb, "Sofia")
	// Someone the user chats with: only people the user knows are suggested (people.md "Suggestions").
	_ = s.AddIdentitySource(ctx, fb, "messenger:1", store.OriginChat, "", 0)
	fbJoe, _, _ := s.EnsureIdentity(ctx, "messenger", "101", "")
	_ = s.SetIdentityName(ctx, fbJoe, "Joe Rivers")
	mail, _, _ := s.EnsureIdentity(ctx, "gmail", "joe@example.com", "")
	_ = s.SetIdentityName(ctx, mail, "joe@example.com")
	_ = s.AddIdentityKey(ctx, mail, "email", "joe@example.com")

	res, err := Sync(ctx, o, "CA", []Contact{
		{Key: "k1", Name: "Sofia Kovac", Phones: []string{"(613) 555-0401"}, Photo: []byte("jpeg")},
		{Key: "k2", Name: "Joe Rivers", Emails: []string{"Joe@Example.com"}},
		{Key: "k3", Name: "Old Friend", Phones: []string{"613 555 0100"}},
		{Key: ""}, // ignored
	})
	if err != nil || res.Cards != 3 || res.Changed != 3 || res.Removed != 0 {
		t.Fatalf("first sync: %+v, %v", res, err)
	}
	cards, _ := s.IdentitiesWithPrefix(ctx, "androidcontacts", "device/")
	if len(cards) != 3 || cards[0].NativeID != "device/k1" || cards[0].Avatar == "" {
		t.Fatalf("cards: %+v", cards)
	}
	if keys, _ := s.IdentityKeys(ctx, cards[2].ID); len(keys) != 1 || keys[0][1] != "+16135550100" {
		t.Errorf("a number without a country code is read in the SIM's region: %v", keys)
	}
	if acc, _ := s.GetAccount(ctx, AccountID("androidcontacts")); acc == nil || acc.Kind != "contacts" || acc.State != StateSynced || acc.StateMessage != "Synced 3 contacts" {
		t.Errorf("account: %+v", acc)
	}

	e := people.NewEngine(s)
	if _, err = e.Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	if personOf(t, s, sms) != personOf(t, s, cards[0].ID) || personOf(t, s, mail) != personOf(t, s, cards[1].ID) {
		t.Error("cards should auto-merge by phone and email")
	}
	// A keyless Messenger identity with the card's unique full name is linked automatically.
	if personOf(t, s, fbJoe) != personOf(t, s, cards[1].ID) {
		t.Error("a unique full name in the contacts should link automatically")
	}
	sugg := e.Suggestions()
	if len(sugg) != 1 || sugg[0].Reason != "Name in your contacts" {
		t.Fatalf("suggestions: %+v", sugg)
	}
	want := [2]int64{personOf(t, s, sms), personOf(t, s, fb)}
	if want[0] > want[1] {
		want[0], want[1] = want[1], want[0]
	}
	if sugg[0].PersonIDs != want {
		t.Errorf("suggested %v, want the SMS contact and Messenger %v", sugg[0].PersonIDs, want)
	}

	// Unchanged contacts change nothing; a deleted contact loses its card.
	res, err = Sync(ctx, o, "CA", []Contact{
		{Key: "k1", Name: "Sofia Kovac", Phones: []string{"+1 613 555 0401"}, Photo: []byte("jpeg")},
		{Key: "k2", Name: "Joe Rivers", Emails: []string{"joe@example.com"}},
	})
	if err != nil || res.Changed != 0 || res.Removed != 1 {
		t.Fatalf("resync: %+v, %v", res, err)
	}
	if cards, _ = s.IdentitiesWithPrefix(ctx, "androidcontacts", "device/"); len(cards) != 2 {
		t.Errorf("after delete: %d cards", len(cards))
	}
	// Access turned off is reported for the Accounts screen.
	if err = SetState(ctx, s, "androidcontacts", StateAccessOff, "Contacts access off"); err != nil {
		t.Fatal(err)
	}
	if acc, _ := s.GetAccount(ctx, AccountID("androidcontacts")); acc == nil || acc.State != StateAccessOff {
		t.Errorf("state after access off: %+v", acc)
	}
}

// Two cards of one person (a contact saved twice) can still be suggested: cards are not networks.
func TestCardsAreNotNetworks(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	o := Options{Network: "androidcontacts", Store: s}
	wa, _, _ := s.EnsureIdentity(ctx, "whatsapp", "16135550001", "")
	_ = s.AddIdentityKey(ctx, wa, "phone", "+16135550001")
	tg, _, _ := s.EnsureIdentity(ctx, "telegram", "77", "")
	_ = s.AddIdentityKey(ctx, tg, "phone", "+16135550002")
	if _, err := Sync(ctx, o, "CA", []Contact{
		{Key: "a", Name: "Joe Rivers", Phones: []string{"+16135550001"}},
		{Key: "b", Name: "Joe Rivers", Phones: []string{"+16135550002"}},
	}); err != nil {
		t.Fatal(err)
	}
	e := people.NewEngine(s)
	if _, err := e.Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	if sugg := e.Suggestions(); len(sugg) != 1 || sugg[0].Reason != "Name in your contacts" {
		t.Errorf("a contact saved twice should be suggested: %+v", sugg)
	}
}
