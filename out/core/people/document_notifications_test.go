package people

import (
	"fmt"
	"reflect"
	"testing"

	"most/core/store"
)

func TestRepairGoogleDocsNotificationPeoplePreservesRealContactsAndHistory(t *testing.T) {
	f := newFixture(t)
	const account = "gmail:fixture"
	if err := f.s.UpsertAccount(f.ctx, &store.Account{ID: account, Kind: "email", Network: "gmail", LoginID: "owner@example.com"}); err != nil {
		t.Fatal(err)
	}
	card := f.ident("maccontacts", "fixture-1", "Alice Stone", "email:alice@example.com")
	personal := f.ident("gmail", "alice@example.com", "Alice Stone", "email:alice@example.com")
	secondAddress := f.ident("gmail", "alice-work@example.com", "Alice S", "email:alice-work@example.com")
	unrelated := f.chatIdent("linkedin:fixture", "linkedin", "fixture-2", "Bob Stone")
	if _, _, err := f.e.Merge(f.ctx, nil, []int64{card, personal, secondAddress}); err != nil {
		t.Fatal(err)
	}
	before, err := f.e.Ops(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var saved []*store.Item
	for i, author := range []string{"Alice Stone", "Bob Stone"} {
		address := fmt.Sprintf("d+fixture%d@docs.google.com", i)
		id := f.ident("gmail", address, author+" (Google Docs)", "email:"+address)
		conv, _, err := f.s.EnsureConversation(f.ctx, fmt.Sprintf("fixture-notice-%d", i), account, "email")
		if err != nil {
			t.Fatal(err)
		}
		item := &store.Item{AccountID: account, ConversationID: conv, Kind: "email", NativeID: fmt.Sprintf("fixture-message-%d", i),
			SenderIdentityID: &id, TS: 1, Summary: "Fixture text", BlobRef: "fixture-raw-mail",
			Payload: []byte(fmt.Sprintf(`{"from":{"name":%q,"addr":%q},"reply_to":[{"addr":%q}]}`, author+" (Google Docs)", address, address))}
		if inserted, err := f.s.InsertItem(f.ctx, item, false); err != nil || !inserted {
			t.Fatalf("insert historical notification: %v", err)
		}
		if _, err := f.s.DB.ExecContext(f.ctx, `INSERT INTO most_person_identity(person_id,identity_id,source) VALUES(?,?,'auto')`, f.personOf(unrelated), id); err != nil {
			t.Fatal(err)
		}
		saved = append(saved, item)
	}
	for range 2 {
		if err := f.s.RepairGoogleDocsNotificationPeople(f.ctx); err != nil {
			t.Fatal(err)
		}
		f.recompute()
		for _, item := range saved {
			actual, err := f.s.GetItem(f.ctx, item.ID)
			if err != nil || actual == nil || actual.SenderIdentityID != nil || actual.ConversationID != item.ConversationID ||
				actual.BlobRef != item.BlobRef || actual.Summary != item.Summary || string(actual.Payload) != string(item.Payload) {
				t.Fatalf("notification lost stored email or kept a service sender: %v", err)
			}
			conv, err := f.s.GetConversation(f.ctx, item.ConversationID)
			if err != nil || conv == nil || conv.ThreadPersonID != nil {
				t.Fatalf("notification retained a projected person thread: %v", err)
			}
		}
		if f.personOf(card) != f.personOf(personal) || f.personOf(card) != f.personOf(secondAddress) ||
			f.personOf(card) == f.personOf(unrelated) || len(f.person(f.personOf(unrelated)).Identities) != 1 || f.suggested(card, unrelated) {
			t.Fatal("existing real contact membership changed or an unrelated suggestion survived")
		}
		after, err := f.e.Ops(f.ctx)
		if err != nil || !reflect.DeepEqual(before, after) {
			t.Fatalf("repair changed explicit decisions: %v", err)
		}
	}
}

func TestAmbiguousSurnameDoesNotJoinSuggestionCluster(t *testing.T) {
	f := newFixture(t)
	surname := f.chatIdent("telegram:fixture", "telegram", "fixture-short", "Stone")
	alice := f.chatIdent("signal:fixture", "signal", "fixture-alice", "Alice Stone")
	bob := f.chatIdent("whatsapp:fixture", "whatsapp", "fixture-bob", "Bob Stone")
	whole := f.chatIdent("messenger:fixture", "messenger", "fixture-whole", "Alice Stone")
	short := f.chatIdent("linkedin:fixture", "linkedin", "fixture-rare-short", "Daphne")
	long := f.chatIdent("signal:fixture", "signal", "fixture-rare-long", "Daphne Bell")
	f.recompute()
	if f.suggested(surname, alice) || f.suggested(surname, bob) || f.suggested(alice, bob) {
		t.Fatal("a surname shared by incompatible full names created a merge suggestion")
	}
	if !f.suggested(alice, whole) || !f.suggested(short, long) {
		t.Fatal("exact full or unambiguous partial name no longer produced a suggestion")
	}
}

func TestRepairGoogleDocsNotificationPeoplePreservesManualMixedDecision(t *testing.T) {
	f := newFixture(t)
	card := f.ident("maccontacts", "fixture-card", "Alice Stone", "email:alice@example.com")
	linkedIn := f.chatIdent("linkedin:fixture", "linkedin", "fixture-identity", "Alice S")
	personal := f.chatIdent("gmail:fixture", "gmail", "alice-work@example.com", "Alice Work")
	first := f.ident("gmail", "d+fixture-a@docs.google.com", "Alice Stone (Google Docs)", "email:d+fixture-a@docs.google.com")
	second := f.ident("gmail", "d+fixture-b@docs.google.com", "Bob Stone (Google Docs)", "email:d+fixture-b@docs.google.com")
	if _, _, err := f.e.Merge(f.ctx, nil, []int64{card, linkedIn, personal, first, second}); err != nil {
		t.Fatal(err)
	}
	before, err := f.e.Ops(f.ctx)
	if err != nil || len(before) != 1 || len(before[0].Args.Identities) != 5 {
		t.Fatalf("fixture did not record one exact mixed decision: %v", err)
	}
	if err := f.s.RepairGoogleDocsNotificationPeople(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.recompute()
	person := f.personOf(card)
	if person != f.personOf(linkedIn) || person != f.personOf(personal) || len(f.person(person).Identities) != 3 {
		t.Fatal("repair failed to keep the three real identities linked and remove just the two service identities")
	}
	after, err := f.e.Ops(f.ctx)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("repair modified the original decision or its provenance: %v", err)
	}
	if _, err := f.e.UndoOps(f.ctx, []string{before[0].ID}); err != nil {
		t.Fatal(err)
	}
	if f.personOf(card) == f.personOf(linkedIn) || f.personOf(card) == f.personOf(personal) {
		t.Fatal("explicit undo did not still act on the original decision")
	}
}
