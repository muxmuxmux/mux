package api

import (
	"encoding/json"
	"testing"
)

func TestMapPeopleSearchFindsPhotoOnlyPersonByLinkedAlias(t *testing.T) {
	c, _ := newBareCore(t)
	add := func(network, native, name string) int64 {
		t.Helper()
		id, _, err := c.Store.EnsureIdentity(c.ctx, network, native, "")
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Store.SetIdentityName(c.ctx, id, name); err != nil {
			t.Fatal(err)
		}
		return id
	}
	gphoto := add("gphotos", "alice example", "Alice Example")
	alias := add("github", "fictional-handle", "Unusual Alias")
	personID, _, err := c.people.Merge(c.ctx, nil, []int64{gphoto, alias})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO most_gphotos_photo (id, photo_key, title, taken_ts, lat1, lon1, updated_ts)
			VALUES (1,'fixture','Example trip',100,40.0,-15.0,100)`,
		`INSERT INTO most_gphotos_tag (photo_id, name_key) VALUES (1,'alice example')`,
	} {
		if _, err = c.Store.DB.ExecContext(c.ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	search := func() []mapPersonMatch {
		t.Helper()
		var result struct {
			People []mapPersonMatch `json:"people"`
		}
		err := json.Unmarshal(call(t, c, "graph.map.search_people", map[string]any{"query": "Unusual Alias"}), &result)
		if err != nil {
			t.Fatal(err)
		}
		return result.People
	}
	if matches := search(); len(matches) != 1 || matches[0].PersonID != personID || matches[0].Place != "" ||
		!matches[0].Photo || matches[0].Lat != 40.0 || matches[0].Lon != -15.0 {
		t.Fatalf("a photo-only alias should resolve to the canonical person: %+v", matches)
	}
	var focus mapFocusResult
	if err = json.Unmarshal(call(t, c, "graph.map.person", map[string]any{"person_id": personID, "photo_limit": 1}), &focus); err != nil {
		t.Fatal(err)
	}
	if len(focus.Places) != 0 || focus.PhotoTotal != 1 || len(focus.Photos) != 1 || focus.Photos[0].ID != 1 {
		t.Fatalf("missing photo-only map projection: %+v", focus)
	}
	if err = c.graph.HidePerson(c.ctx, personID); err != nil {
		t.Fatal(err)
	}
	if matches := search(); len(matches) != 0 {
		t.Fatalf("hidden identities still map-searchable: %+v", matches)
	}
}
