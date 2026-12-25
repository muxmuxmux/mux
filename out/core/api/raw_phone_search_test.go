package api

import (
	"encoding/json"
	"testing"
	"time"

	"most/core/people"
	"most/core/sources/devicecontacts"
	"most/core/store"
)

func TestRawPhoneSearchRespectsAddressBookScopeAndKeepsAmbiguity(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	previous := people.DefaultRegion()
	people.SetDefaultRegion("CA")
	t.Cleanup(func() { people.SetDefaultRegion(previous) })
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const number = "(020) 7946-0109"
	name := map[string]string{"androidcontacts": "Alice Fixture", "maccontacts": "Bob Fixture"}
	for network, label := range name {
		_, err := devicecontacts.Sync(ctx, devicecontacts.Options{Network: network, Store: c.Store}, "CA",
			[]devicecontacts.Contact{{Key: "fixture", Name: label, Phones: []string{number}}})
		must(err)
		id, _, err := c.Store.EnsureIdentity(ctx, network, devicecontacts.NativeID("fixture"), "")
		must(err)
		keys, err := c.Store.IdentityKeys(ctx, id)
		must(err)
		if len(keys) != 0 {
			t.Fatal("unknown country imported as a canonical phone key")
		}
	}
	_, err := c.people.Recompute(ctx)
	must(err)
	work, err := c.Store.CreateProfile(ctx, "Fixture work", "", "")
	must(err)
	must(c.Store.SetAccountMember(ctx, work.ID, "androidcontacts:device", true))

	assertPeople := func(actual []*people.PersonSummary, networks ...string) {
		t.Helper()
		if len(actual) != len(networks) {
			t.Fatalf("matched %d people, want %d", len(actual), len(networks))
		}
		want := make(map[string]bool, len(networks))
		for _, network := range networks {
			want[network] = true
		}
		for _, person := range actual {
			if len(person.Identities) != 1 || !want[person.Identities[0].Network] || person.DisplayName != name[person.Identities[0].Network] {
				t.Fatal("result included the wrong contact identity or display name")
			}
			delete(want, person.Identities[0].Network)
		}
	}
	query := func(profile, text string, rail *store.HubFilter, networks ...string) {
		t.Helper()
		params := map[string]any{"profile_id": profile, "query": text, "scope": "hub", "rail": rail}
		var hub SearchResponse
		must(json.Unmarshal(call(t, c, "search.query", params), &hub))
		var ranked []*people.PersonSummary
		for _, row := range hub.Results {
			if row.Person != nil {
				ranked = append(ranked, row.Person.PersonSummary)
			}
		}
		assertPeople(ranked, networks...)
	}
	query(store.EverythingProfile, number, nil, "androidcontacts", "maccontacts")
	query(work.ID, number, nil, "androidcontacts")
	query(store.GlobalProfile, number, nil, "maccontacts")
	query(work.ID, number, &store.HubFilter{AccountIDs: []string{"maccontacts:device"}})
	query(store.EverythingProfile, "+44 20 7946 0109", nil)
	query(store.EverythingProfile, "79460109", nil)
	var persons []*people.PersonSummary
	must(json.Unmarshal(call(t, c, "people.search", map[string]any{"profile_id": work.ID, "query": number}), &persons))
	assertPeople(persons, "androidcontacts")
	var directory []*DirectoryRow
	must(json.Unmarshal(call(t, c, "people.directory", map[string]any{"profile_id": work.ID, "query": number}), &directory))
	if len(directory) != 1 || directory[0].DisplayName != name["androidcontacts"] {
		t.Fatal("People directory did not preserve the exact address-book profile")
	}
	must(devicecontacts.SetState(ctx, c.Store, "androidcontacts", devicecontacts.StateAccessOff, ""))
	query(work.ID, number, nil)
	_, err = devicecontacts.Sync(ctx, devicecontacts.Options{Network: "androidcontacts", Store: c.Store}, "CA", nil)
	must(err)
	query(work.ID, number, nil)
	query(store.EverythingProfile, number, nil, "maccontacts")
}

// People search answers from the read pool: it does not wait for a write in progress.
func TestPeopleSearchByNumberDoesNotWaitForAWrite(t *testing.T) {
	c, _ := newBareCore(t)
	previous := people.DefaultRegion()
	people.SetDefaultRegion("CA")
	t.Cleanup(func() { people.SetDefaultRegion(previous) })
	const number = "(020) 7946-0109"
	if _, err := devicecontacts.Sync(c.ctx, devicecontacts.Options{Network: "androidcontacts", Store: c.Store}, "CA",
		[]devicecontacts.Contact{{Key: "fixture", Name: "Alice Fixture", Phones: []string{number}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.people.Recompute(c.ctx); err != nil {
		t.Fatal(err)
	}
	write, err := c.Store.DB.BeginTx(c.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = write.Rollback() }()
	request, err := json.Marshal(map[string]any{"method": "people.search", "params": map[string]any{"query": number}})
	if err != nil {
		t.Fatal(err)
	}
	answer := make(chan []byte, 1)
	go func() { answer <- c.Call(request) }()
	select {
	case raw := <-answer:
		var response struct {
			OK     bool
			Result []*people.PersonSummary
		}
		if err := json.Unmarshal(raw, &response); err != nil || !response.OK || len(response.Result) != 1 {
			t.Fatalf("answer: %s (%v)", raw, err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the search waited for the write")
	}
}
