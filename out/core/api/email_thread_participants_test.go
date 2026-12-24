package api

import (
	"encoding/json"
	"slices"
	"testing"

	"most/core/mailparticipants"
	"most/core/sources/gmail"
	"most/core/store"
)

func TestEmailThreadParticipantsBaselineChangesAndSelf(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	const account = "gmail:participants-fixture"
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "email", Network: gmail.Network,
		RemoteName: "me@example.com", LoginID: "me@example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Store.DB.ExecContext(ctx, `INSERT INTO most_self_identity (network, native_id, state, ts) VALUES ('gmail', 'me.alias@example.com', 'mine', 1)`); err != nil {
		t.Fatal(err)
	}
	conv, _, err := c.Store.EnsureConversation(ctx, "participants-thread", account, "email_thread")
	if err != nil {
		t.Fatal(err)
	}
	carolIdentity, _, err := c.Store.EnsureIdentity(ctx, "maccontacts", "Carol", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Store.AddIdentityKey(ctx, carolIdentity, "email", "carol@example.org"); err != nil {
		t.Fatal(err)
	}
	var carol int64
	if err = c.Store.DB.QueryRowContext(ctx, "INSERT INTO most_person (display_name) VALUES ('Carol') RETURNING id").Scan(&carol); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Store.DB.ExecContext(ctx, "INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (?, ?, 'manual')", carol, carolIdentity); err != nil {
		t.Fatal(err)
	}
	alice := gmail.Address{Name: "Alice", Addr: "alice@example.com"}
	bob := gmail.Address{Name: "Bob", Addr: "bob@example.com"}
	me := gmail.Address{Name: "Me", Addr: "me@example.com"}
	insert := func(native string, ts int64, own bool, p gmail.Payload) int64 {
		t.Helper()
		raw, _ := json.Marshal(p)
		item := &store.Item{AccountID: account, ConversationID: conv, NativeID: native, Kind: "email", TS: ts, FromMe: own, Payload: raw}
		if _, err := c.Store.InsertItem(ctx, item, false); err != nil {
			t.Fatal(err)
		}
		return item.ID
	}
	// Inserted out of order: the baseline is the first by time.
	second := insert("p-2", 20, true, gmail.Payload{From: gmail.Address{Addr: "ME.alias@example.com"}, To: []gmail.Address{alice, bob}})
	first := insert("p-1", 10, false, gmail.Payload{From: alice, To: []gmail.Address{me, bob}})
	third := insert("p-3", 30, false, gmail.Payload{From: alice, To: []gmail.Address{bob}, Cc: []gmail.Address{me, {Name: "Carol", Addr: "carol@example.org"}}})

	got, err := c.emailThreadParticipants(ctx, conv, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.FirstItemID != first {
		t.Fatalf("baseline item = %d, want %d", got.FirstItemID, first)
	}
	if _, ok := got.Points[second]; ok {
		t.Fatalf("a reply from the user's alias is not a change: %+v", got.Points)
	}
	want := []mailparticipants.Change{
		{Kind: mailparticipants.Moved, Addr: "me@example.com", Name: "Me", Self: true, Role: mailparticipants.RoleCc, From: mailparticipants.RoleTo},
		{Kind: mailparticipants.Added, Addr: "carol@example.org", Name: "Carol", Role: mailparticipants.RoleCc},
	}
	if p := got.Points[third]; !slices.Equal(p.Changes, want) {
		t.Fatalf("change point:\n got %+v\nwant %+v", p.Changes, want)
	}
	var carolEntry *threadParticipant
	for i, e := range got.Roster {
		if e.Addr == "carol@example.org" {
			carolEntry = &got.Roster[i]
		}
		if e.Self && slices.Contains(e.Roles, mailparticipants.RoleFrom) {
			t.Fatalf("the user is listed as From: %+v", e)
		}
	}
	if carolEntry == nil || carolEntry.Contact == nil || carolEntry.Contact.PersonID != carol || carolEntry.Baseline {
		t.Fatalf("Carol must be a later participant linked to her contact: %+v", got.Roster)
	}

	display, err := c.emailDisplayFor(third, "")
	if err != nil || !slices.Equal(display.Self, []string{"me@example.com"}) {
		t.Fatalf("display self = %v, %v", display.Self, err)
	}
	display, err = c.emailDisplayFor(second, "")
	if err != nil || !slices.Equal(display.Self, []string{"me.alias@example.com"}) {
		t.Fatalf("a marked own address is the user's: %v, %v", display.Self, err)
	}

	profile, err := c.Store.CreateProfile(ctx, "Other fixture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	scoped, err := c.emailThreadParticipants(ctx, conv, profile.ID)
	if err != nil || len(scoped.Roster) != 0 || len(scoped.Points) != 0 || scoped.FirstItemID != 0 {
		t.Fatalf("a thread outside the profile must reveal nothing: %+v, %v", scoped, err)
	}
}

// participantsHiddenFixture is an email thread of the given size whose every email names Carol, a
// visible contact, and the given number of people hidden in Graph.
func participantsHiddenFixture(t testing.TB, c *Core, emails, hiddenPeople int) (conv int64, carol int64) {
	t.Helper()
	ctx := c.ctx
	const account = "gmail:participants-hidden-fixture"
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "email", Network: gmail.Network,
		RemoteName: "me@example.com", LoginID: "me@example.com"}); err != nil {
		t.Fatal(err)
	}
	conv, _, err := c.Store.EnsureConversation(ctx, "participants-hidden-thread", account, "email_thread")
	if err != nil {
		t.Fatal(err)
	}
	add := func(name, address string) int64 {
		t.Helper()
		identity, _, err := c.Store.EnsureIdentity(ctx, "maccontacts", name, "")
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Store.AddIdentityKey(ctx, identity, "email", address); err != nil {
			t.Fatal(err)
		}
		var person int64
		if err = c.Store.DB.QueryRowContext(ctx, "INSERT INTO most_person (display_name) VALUES (?) RETURNING id", name).Scan(&person); err != nil {
			t.Fatal(err)
		}
		if _, err = c.Store.DB.ExecContext(ctx, "INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (?, ?, 'manual')", person, identity); err != nil {
			t.Fatal(err)
		}
		return person
	}
	carol = add("Carol", "carol@example.org")
	cc := []gmail.Address{{Name: "Carol", Addr: "carol@example.org"}}
	for i := 0; i < hiddenPeople; i++ {
		address := "hidden" + idStr(int64(i)) + "@example.org"
		if err = c.graph.HidePerson(ctx, add("Hidden "+idStr(int64(i)), address)); err != nil {
			t.Fatal(err)
		}
		cc = append(cc, gmail.Address{Addr: address})
	}
	raw, _ := json.Marshal(gmail.Payload{From: gmail.Address{Name: "Alice", Addr: "alice@example.com"},
		To: []gmail.Address{{Addr: "me@example.com"}}, Cc: cc})
	for i := 0; i < emails; i++ {
		item := &store.Item{AccountID: account, ConversationID: conv, NativeID: "hidden-" + idStr(int64(i)), Kind: "email", TS: int64(10 + i), Payload: raw}
		if _, err := c.Store.InsertItem(ctx, item, false); err != nil {
			t.Fatal(err)
		}
	}
	return conv, carol
}

// A person hidden in Graph is never a participant's contact, on any email of the thread.
func TestEmailThreadParticipantsLeaveHiddenPeopleUnlinked(t *testing.T) {
	c, _ := newBareCore(t)
	conv, carol := participantsHiddenFixture(t, c, 3, 2)
	got, err := c.emailThreadParticipants(c.ctx, conv, "")
	if err != nil {
		t.Fatal(err)
	}
	linked := map[string]int64{}
	listed := map[string]bool{}
	for _, e := range got.Roster {
		listed[e.Addr] = true
		if e.Contact != nil {
			linked[e.Addr] = e.Contact.PersonID
		}
	}
	if !listed["hidden0@example.org"] || !listed["hidden1@example.org"] || len(linked) != 1 || linked["carol@example.org"] != carol {
		t.Fatalf("roster links %v, want the hidden people listed and only Carol linked: %+v", linked, got.Roster)
	}
}

func BenchmarkEmailThreadParticipantsWithHiddenPeople(b *testing.B) {
	c, _ := newBareCore(b)
	conv, _ := participantsHiddenFixture(b, c, 40, 20)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := c.emailThreadParticipants(c.ctx, conv, ""); err != nil {
			b.Fatal(err)
		}
	}
}
