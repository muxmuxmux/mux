package api

import (
	"encoding/json"
	"fmt"
	"testing"

	"most/core/people"
	"most/core/store"
)

func TestPeopleSearchAppliesProfileBeforeResultLimit(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	profile, err := c.Store.CreateProfile(ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	const name = "Alice Example"
	personID, conversationID := netPerson(t, c, "telegram", name, "in-profile", "Hello")
	if err = c.Store.SetAccountMember(ctx, profile.ID, "telegram:1", true); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Store.DB.ExecContext(ctx, "UPDATE most_conversation SET last_activity_ts = 1 WHERE id = ?", conversationID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		netPerson(t, c, "whatsapp", name, fmt.Sprintf("outside-profile-%d", i), "Hello")
	}

	for _, query := range []string{"", name} {
		t.Run("query="+query, func(t *testing.T) {
			var result []*people.PersonSummary
			params := map[string]any{"profile_id": store.EverythingProfile, "query": query, "limit": 1}
			if err := json.Unmarshal(call(t, c, "people.search", params), &result); err != nil {
				t.Fatal(err)
			}
			if len(result) != 1 || result[0].ID == personID {
				t.Fatalf("fixture did not rank an outside person above the in-profile result: %+v", result)
			}
			params["profile_id"] = profile.ID
			if err := json.Unmarshal(call(t, c, "people.search", params), &result); err != nil {
				t.Fatal(err)
			}
			if len(result) != 1 || result[0].ID != personID {
				t.Fatalf("eligible person %d missing: %+v", personID, result)
			}
		})
	}
}

func TestPeopleSearchFindsSavedIdentityHandle(t *testing.T) {
	c, _ := newBareCore(t)
	personID, _ := netPerson(t, c, "telegram", "Alice Example", "123456", "Hello")
	identityID, _, err := c.Store.EnsureIdentity(c.ctx, "telegram", "123456", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Store.SetIdentityHandle(c.ctx, identityID, "mountaintraveler"); err != nil {
		t.Fatal(err)
	}
	var result []*people.PersonSummary
	if err = json.Unmarshal(call(t, c, "people.search", map[string]any{"query": "mountaintraveler"}), &result); err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 || result[0].ID != personID {
		t.Fatalf("saved handle did not resolve person %d: %+v", personID, result)
	}
}

func TestFormattedPhoneInInboxAndPeopleSearchKeepsExactProfile(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	priorRegion := people.DefaultRegion()
	t.Cleanup(func() { people.SetDefaultRegion(priorRegion) })
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	seed := func(network, name, native, phone string) int64 {
		t.Helper()
		person, _ := netPerson(t, c, network, name, native, "Fixture")
		identity, _, err := c.Store.EnsureIdentity(ctx, network, native, "")
		must(err)
		must(c.Store.AddIdentityKey(ctx, identity, "phone", phone))
		return person
	}
	seattle := seed("telegram", "Alice Fixture", "alice-seattle", "+12065550109")
	otherArea := seed("whatsapp", "Bob Fixture", "bob-other-area", "+14255550109")
	london := seed("whatsapp", "Carol Fixture", "carol-london", "+442079460109")
	work, err := c.Store.CreateProfile(ctx, "Fixture work", "", "")
	must(err)
	must(c.Store.SetAccountMember(ctx, work.ID, "telegram:1", true))
	check := func(query, profile string, personID int64) {
		t.Helper()
		params := map[string]any{"profile_id": profile, "query": query, "limit": 15}
		var local []people.PersonSummary
		must(json.Unmarshal(call(t, c, "people.search", params), &local))
		params["scope"] = "hub"
		var hub SearchResponse
		must(json.Unmarshal(call(t, c, "search.query", params), &hub))
		var ranked []int64
		for _, row := range hub.Results {
			if row.Person != nil {
				ranked = append(ranked, row.Person.ID)
			}
		}
		if personID == 0 {
			if len(local) != 0 || len(ranked) != 0 {
				t.Fatal("out-of-scope formatted number matched")
			}
			return
		}
		if len(local) != 1 || local[0].ID != personID || len(ranked) != 1 || ranked[0] != personID {
			t.Fatalf("exact phone person %d not preserved in both search paths: local=%d ranked=%v", personID, len(local), ranked)
		}
	}
	people.SetDefaultRegion("US")
	for _, query := range []string{"(206) 555-0109", "+1 206 555-0109", "00 1 206 555-0109"} {
		check(query, store.EverythingProfile, seattle)
		check(query, work.ID, seattle)
	}
	check("555-0109", work.ID, seattle) // Same suffix elsewhere must stay scoped.
	check("+1 425 555-0109", store.EverythingProfile, otherArea)
	check("+1 425 555-0109", work.ID, 0)
	people.SetDefaultRegion("GB")
	check("020 7946-0109", store.EverythingProfile, london)
	check("00 44 20 7946 0109", store.EverythingProfile, london)
}

func TestPeopleSearchRanksExactPrefixThenScopedNameTypo(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	profile, err := c.Store.CreateProfile(ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	exact, _ := netPerson(t, c, "whatsapp", "Nadja Vega", "profile-one", "Hello")
	prefix, _ := netPerson(t, c, "whatsapp", "Nadja Vega Silva", "profile-two", "Hello")
	// Only the identity has this spelling. The person's chosen name differs.
	fuzzy, _ := netPerson(t, c, "telegram", "Saved contact", "profile-three", "Hello")
	identity, _, err := c.Store.EnsureIdentity(ctx, "telegram", "profile-three", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Store.DB.ExecContext(ctx, "UPDATE most_identity SET display_name = ? WHERE id = ?", "Ndaja Vega", identity); err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SetAccountMember(ctx, profile.ID, "telegram:1", true); err != nil {
		t.Fatal(err)
	}
	result := func(query, scope string, limit int) []*people.PersonSummary {
		t.Helper()
		var result []*people.PersonSummary
		if err := json.Unmarshal(call(t, c, "people.search", map[string]any{
			"profile_id": scope, "query": query, "limit": limit,
		}), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	rows := result("nadja vega", store.EverythingProfile, 3)
	if len(rows) != 3 || rows[0].ID != exact || rows[1].ID != prefix || rows[2].ID != fuzzy {
		t.Fatalf("exact, prefix and typo did not rank in that order: %+v", rows)
	}
	if rows := result("nadja vega", profile.ID, 1); len(rows) != 1 || rows[0].ID != fuzzy {
		t.Fatalf("out-of-profile names hid the eligible local typo match: %+v", rows)
	}
	netPerson(t, c, "telegram", "riverwatch@example.com", "profile-four", "Hello")
	if rows := result("rivreatch", profile.ID, 20); len(rows) != 0 {
		t.Fatalf("converted an address spelling into a person hit: %+v", rows)
	}
}
