package people

import (
	"encoding/json"
	"testing"

	"most/core/store"
)

// people.md "Marking yourself": a marked address joins the self, its email counts as sent by the
// user, it is never suggested, and removing the mark restores all of it.
func TestMarkSelf(t *testing.T) {
	f := newFixture(t)
	ctx := f.ctx
	acct := "gmail:alice@example.com"
	if err := f.s.UpsertAccount(ctx, &store.Account{ID: acct, Kind: "email", Network: "gmail", LoginID: "alice@example.com"}); err != nil {
		t.Fatal(err)
	}
	mail := func(addr, name string) int64 {
		id := f.ident("gmail", addr, name, "email:"+addr)
		if err := f.s.AddIdentitySource(ctx, id, acct, "email", "", 0); err != nil {
			t.Fatal(err)
		}
		return id
	}
	me := mail("alice@example.com", "Alice")
	alias := mail("alice.alias@example.com", "Alice Smith")
	bob := mail("bob@example.com", "Bob")
	// A Telegram "Alice Smith" the user chats with: a name suggestion with the alias.
	tg := f.ident("telegram", "555", "Alice Smith")
	dm, _, err := f.s.EnsureConversation(ctx, "!tg", "telegram:1", "dm")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.s.AddConversationIdentity(ctx, dm, tg); err != nil {
		t.Fatal(err)
	}

	// Email from the alias to Bob, not in the sent folder; and a sent message whose Reply-To is
	// another of the user's addresses.
	thread, _, err := f.s.EnsureConversation(ctx, "gmail:t1", acct, "email_thread")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []int64{alias, bob} {
		if err = f.s.AddConversationIdentity(ctx, thread, m); err != nil {
			t.Fatal(err)
		}
	}
	fromAlias := &store.Item{AccountID: acct, ConversationID: thread, Kind: "email", NativeID: "m1", TS: 1, Payload: json.RawMessage(`{}`), SenderIdentityID: &alias}
	if _, err = f.s.InsertItem(ctx, fromAlias, false); err != nil {
		t.Fatal(err)
	}
	sent := &store.Item{AccountID: acct, ConversationID: thread, Kind: "email", NativeID: "m2", TS: 2, FromMe: true, SenderIdentityID: &me,
		Payload: json.RawMessage(`{"reply_to":[{"addr":"Alice.Forward@example.com"}]}`)}
	if _, err = f.s.InsertItem(ctx, sent, false); err != nil {
		t.Fatal(err)
	}
	f.recompute()

	fromMe := func() bool {
		t.Helper()
		var v bool
		if err := f.s.DB.QueryRow(`SELECT from_me FROM most_item WHERE native_id = 'm1'`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	suggested := func() bool {
		for _, s := range f.e.Suggestions() {
			for _, p := range s.PersonIDs {
				if p == f.personOf(alias) {
					return true
				}
			}
		}
		return false
	}
	if f.person(f.personOf(alias)).IsSelf || fromMe() || !suggested() {
		t.Fatalf("before marking: self %v, from me %v, suggested %v", f.person(f.personOf(alias)).IsSelf, fromMe(), suggested())
	}
	cands, err := f.e.SelfCandidates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 1 || cands[0].NativeID != "alice.forward@example.com" || cands[0].Messages != 1 {
		t.Fatalf("candidates %+v", cands)
	}

	if _, err = f.e.MarkSelf(ctx, []int64{f.personOf(alias)}, nil); err != nil {
		t.Fatal(err)
	}
	if !f.person(f.personOf(alias)).IsSelf || !fromMe() || suggested() {
		t.Fatalf("after marking: self %v, from me %v, suggested %v", f.person(f.personOf(alias)).IsSelf, fromMe(), suggested())
	}
	if f.person(f.personOf(bob)).IsSelf {
		t.Fatal("bob became self")
	}
	addrs, err := f.e.SelfAddresses(ctx)
	if err != nil {
		t.Fatal(err)
	}
	marked := map[string]bool{}
	for _, a := range addrs {
		marked[a.NativeID] = a.Marked
	}
	if len(addrs) != 2 || marked["alice@example.com"] || !marked["alice.alias@example.com"] {
		t.Fatalf("my addresses %+v", addrs)
	}

	if _, err = f.e.UnmarkSelf(ctx, []int64{alias}); err != nil {
		t.Fatal(err)
	}
	if f.person(f.personOf(alias)).IsSelf || fromMe() || !suggested() {
		t.Fatalf("after unmarking: self %v, from me %v, suggested %v", f.person(f.personOf(alias)).IsSelf, fromMe(), suggested())
	}

	// Not me hides a candidate; This is me on a candidate with no identity yet is kept for later.
	if _, err = f.e.MarkSelfRef(ctx, Ref{"gmail", "alice.forward@example.com"}, SelfNotMine); err != nil {
		t.Fatal(err)
	}
	if cands, _ = f.e.SelfCandidates(ctx); len(cands) != 0 {
		t.Fatalf("dismissed candidate still offered: %+v", cands)
	}

	// This address is mine on one identity of someone else's person splits it off first.
	old := mail("alice.old@example.com", "")
	f.ident("androidcontacts", "acct/bob", "Bob", "email:bob@example.com", "email:alice.old@example.com")
	f.recompute()
	if f.personOf(old) != f.personOf(bob) {
		t.Fatal("the card should group the old address with Bob")
	}
	if _, err = f.e.MarkSelf(ctx, nil, []int64{old}); err != nil {
		t.Fatal(err)
	}
	if f.personOf(old) == f.personOf(bob) || !f.person(f.personOf(old)).IsSelf || f.person(f.personOf(bob)).IsSelf {
		t.Fatalf("split on marking: old %d bob %d", f.personOf(old), f.personOf(bob))
	}
}

// A handle stored with capitals is marked under its lowercased key and still matches; the self
// profile lists its marks, and This isn't me removes them (people.md "Marking yourself").
func TestMarkSelfMixedCaseAndThisIsntMe(t *testing.T) {
	f := newFixture(t)
	ctx := f.ctx
	if err := f.s.UpsertAccount(ctx, &store.Account{ID: "whatsapp:16135550100", Kind: "chat", Network: "whatsapp", LoginID: "16135550100"}); err != nil {
		t.Fatal(err)
	}
	f.ident("whatsapp", "16135550100", "Alice", "phone:+16135550100")
	handle := f.ident("imessage", "Alice.Alias@Example.com", "Alice A", "email:alice.alias@example.com")
	f.recompute()
	if f.person(f.personOf(handle)).IsSelf {
		t.Fatal("self before marking")
	}
	if _, err := f.e.MarkSelf(ctx, []int64{f.personOf(handle)}, nil); err != nil {
		t.Fatal(err)
	}
	d := f.person(f.personOf(handle))
	if !d.IsSelf || len(d.SelfMarked) != 1 || d.SelfMarked[0] != handle {
		t.Fatalf("after marking: self %v, marked %v", d.IsSelf, d.SelfMarked)
	}
	if _, err := f.e.UnmarkSelf(ctx, d.SelfMarked); err != nil {
		t.Fatal(err)
	}
	if d = f.person(f.personOf(handle)); d.IsSelf || len(d.SelfMarked) != 0 {
		t.Fatalf("after This isn't me: self %v, marked %v", d.IsSelf, d.SelfMarked)
	}
}
