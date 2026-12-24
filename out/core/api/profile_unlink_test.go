package api

import (
	"slices"
	"testing"

	"most/core/store"
)

func TestProfileUnlinkProtectsSignedInIdentity(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: "whatsapp:16135550101", Kind: "chat",
		Network: "whatsapp", LoginID: "16135550101"}); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, native := range []string{"16135550101", "lid-77", "16135550102"} {
		id, _, err := c.Store.EnsureIdentity(ctx, "whatsapp", native, "")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if _, err := c.Store.DB.ExecContext(ctx, `CREATE TABLE whatsmeow_lid_map (lid TEXT PRIMARY KEY, pn TEXT NOT NULL);
		INSERT INTO whatsmeow_lid_map VALUES ('77', '16135550101')`); err != nil {
		t.Fatal(err)
	}
	personID, _, err := c.people.Merge(ctx, nil, ids)
	if err != nil {
		t.Fatal(err)
	}
	person, err := c.people.Person(ctx, personID)
	if err != nil || person == nil || !person.IsSelf {
		t.Fatalf("fixture self contact: %+v, %v", person, err)
	}
	got, err := c.profileUnlinkable(ctx, person, store.EverythingProfile, nil)
	if err != nil || !slices.Equal(got, ids[2:]) {
		t.Fatalf("ownership protection: %v, %v", got, err)
	}
	params := map[string]any{"person_id": personID, "profile_id": store.EverythingProfile}
	for _, protected := range ids[:2] {
		params["identity_ids"] = []int64{protected}
		if err := callErr(c, "person.unlink_identities", params); err == "" {
			t.Fatal("unlinked a signed-in identity or its verified alias")
		}
	}
	params["identity_ids"] = ids[2:]
	call(t, c, "person.unlink_identities", params)
	person, err = c.people.Person(ctx, personID)
	if err != nil || person == nil || !person.IsSelf || len(person.Identities) != 2 {
		t.Fatalf("unlink did not preserve account identities: %+v, %v", person, err)
	}
}

// An unlink takes one unlinkable identity, or exactly the identities behind one route. It never
// takes every identity, a repeated one, or a set that is no single route's.
func TestExactProfileUnlinkTakesOneIdentityOrOneRoute(t *testing.T) {
	allowed := []int64{1, 2, 3, 4}
	routes := []personDefaultRoute{{IdentityIDs: []int64{3, 2}}, {IdentityIDs: []int64{1, 2, 4}}, {IdentityIDs: []int64{1, 5}}, {}}
	for _, tc := range []struct {
		name  string
		ids   []int64
		total int
		want  bool
	}{
		{"nothing", nil, 5, false},
		{"one unlinkable identity", []int64{4}, 5, true},
		{"one protected identity", []int64{5}, 5, false},
		{"a route's identities in any order", []int64{2, 3}, 5, true},
		{"a route's identities with one repeated", []int64{2, 3, 3}, 5, false},
		{"part of a route", []int64{1, 2}, 5, false},
		{"two routes' identities together", []int64{1, 2, 3, 4}, 5, false},
		{"unlinkable identities of no single route", []int64{3, 4}, 5, false},
		{"a route with a protected identity", []int64{1, 5}, 5, false},
		{"every identity", []int64{2, 3}, 2, false},
	} {
		if got := exactProfileUnlink(tc.ids, allowed, tc.total, routes); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	// The check leaves the caller's order alone: Split receives the same list.
	ids := []int64{3, 2}
	if !exactProfileUnlink(ids, allowed, 5, routes) || !slices.Equal(ids, []int64{3, 2}) {
		t.Errorf("ids reordered to %v", ids)
	}
}
