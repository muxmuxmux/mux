package api

import (
	"encoding/json"
	"testing"

	"most/core/people"
	"most/core/store"
)

// A contact saved from mux resolves to the person its keys join: the existing WhatsApp chat with
// that number, without a merge suggestion. A card not read yet says so.
func TestSavedPhoneContactJoinsExistingChat(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: "whatsapp:1", Network: "whatsapp", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	wa, _, _ := c.Store.EnsureIdentity(ctx, "whatsapp", "16135550111", "")
	_ = c.Store.AddIdentityKey(ctx, wa, "phone", "+16135550111")
	_ = c.Store.AddIdentitySource(ctx, wa, "whatsapp:1", store.OriginChat, "", 0)
	card, _, _ := c.Store.EnsureIdentity(ctx, "androidcontacts", "device/alice-key", "")
	_ = c.Store.SetIdentityName(ctx, card, "Alice Example")
	_ = c.Store.AddIdentityKey(ctx, card, "phone", "+16135550111")

	var got map[string]int64
	if err := json.Unmarshal(call(t, c, "contacts.card_person", map[string]string{"lookup_key": "alice-key"}), &got); err != nil {
		t.Fatal(err)
	}
	if got["person_id"] == 0 || got["person_id"] != batchPersonOf(t, c, wa) {
		t.Fatalf("person = %v, WhatsApp person = %d", got, batchPersonOf(t, c, wa))
	}
	for _, s := range c.people.Suggestions() {
		if s.PersonIDs[0] == got["person_id"] || s.PersonIDs[1] == got["person_id"] {
			t.Errorf("the saved contact made a merge suggestion: %q", s.Reason)
		}
	}
	if failure := callErr(c, "contacts.card_person", map[string]string{"lookup_key": "not-synced"}); failure == "" {
		t.Error("an unsynced card resolved")
	}
}

// A contact saved to the Mac's Contacts resolves through its maccontacts card the same way.
func TestSavedMacContactResolves(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	card, _, _ := c.Store.EnsureIdentity(ctx, "maccontacts", "device/ABC-123:ABPerson", "")
	_ = c.Store.SetIdentityName(ctx, card, "Bob Example")
	_ = c.Store.AddIdentityKey(ctx, card, "email", "bob@example.com")
	var got map[string]int64
	if err := json.Unmarshal(call(t, c, "contacts.card_person", map[string]string{"network": "maccontacts", "lookup_key": "ABC-123:ABPerson"}), &got); err != nil {
		t.Fatal(err)
	}
	if got["person_id"] == 0 || got["person_id"] != batchPersonOf(t, c, card) {
		t.Fatalf("person = %v", got)
	}
}

// The dial pad matches a typed number to the person holding it, in any spelling; an unknown or
// incomplete number matches nobody.
func TestDialPadNumberMatchesPerson(t *testing.T) {
	c, _ := newBareCore(t)
	people.SetDefaultRegion("CA")
	t.Cleanup(func() { people.SetDefaultRegion("") })
	ctx := c.ctx
	wa, _, _ := c.Store.EnsureIdentity(ctx, "whatsapp", "16135550111", "")
	_ = c.Store.SetIdentityName(ctx, wa, "Alice Example")
	_ = c.Store.AddIdentityKey(ctx, wa, "phone", "+16135550111")
	if _, err := c.people.Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	for _, typed := range []string{"+1 613 555 0111", "(613) 555-0111", "16135550111"} {
		var got struct {
			PersonID int64  `json:"person_id"`
			Name     string `json:"name"`
		}
		if err := json.Unmarshal(call(t, c, "contacts.person_by_phone", map[string]string{"number": typed}), &got); err != nil {
			t.Fatal(err)
		}
		if got.PersonID != batchPersonOf(t, c, wa) {
			t.Errorf("%q matched %+v", typed, got)
		}
	}
	for _, typed := range []string{"613555", "+1 613 555 0199", "*#06#"} {
		var got struct {
			PersonID int64 `json:"person_id"`
		}
		_ = json.Unmarshal(call(t, c, "contacts.person_by_phone", map[string]string{"number": typed}), &got)
		if got.PersonID != 0 {
			t.Errorf("%q matched person %d", typed, got.PersonID)
		}
	}
}

func TestDialPadScopesExactIdentityAndReportsSharedNumber(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	const number = "+16135550107"
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	identity := func(person int, network, native, account, key string) {
		t.Helper()
		must(c.Store.UpsertAccount(ctx, &store.Account{ID: account, Network: network, Kind: "chat"}))
		id, _, err := c.Store.EnsureIdentity(ctx, network, native, "")
		must(err)
		must(c.Store.AddIdentitySource(ctx, id, account, store.OriginChat, "", 0))
		if key != "" {
			must(c.Store.AddIdentityKey(ctx, id, "phone", key))
		}
		_, err = c.Store.DB.ExecContext(ctx, "INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (?, ?, 'manual')", person, id)
		must(err)
	}
	_, err := c.Store.DB.ExecContext(ctx, "INSERT INTO most_person (id, display_name) VALUES (11, 'Alice Fixture'), (22, 'Bob Fixture')")
	must(err)
	identity(11, "whatsapp", "outside", "whatsapp:outside", number)
	identity(11, "telegram", "no-number", "telegram:work", "")
	identity(22, "signal", "work", "signal:work", number)
	identity(22, "signal", "work-second", "signal:work", number)
	work, err := c.Store.CreateProfile(ctx, "Work fixture", "", "")
	must(err)
	must(c.Store.SetAccountMember(ctx, work.ID, "telegram:work", true))
	must(c.Store.SetAccountMember(ctx, work.ID, "signal:work", true))
	read := func(profile string) dialContactMatch {
		t.Helper()
		var got dialContactMatch
		must(json.Unmarshal(call(t, c, "contacts.person_by_phone", map[string]string{"number": number, "profile_id": profile}), &got))
		return got
	}
	if got := read(work.ID); got.PersonID != 22 || got.Ambiguous {
		t.Fatalf("work match = %+v", got)
	}
	if got := read(store.GlobalProfile); got.PersonID != 11 || got.Ambiguous {
		t.Fatalf("global match = %+v", got)
	}
	if got := read(store.EverythingProfile); got.PersonID != 0 || !got.Ambiguous {
		t.Fatalf("shared number = %+v", got)
	}
}
