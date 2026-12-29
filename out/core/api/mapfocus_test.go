package api

import (
	"encoding/json"
	"testing"

	"most/core/graph"
	"most/core/sources/gphotos"
	"most/core/store"
)

func TestMapPhotoLayerRespectsActiveProfileAndSource(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(gphotos.EnsureAccount(ctx, c.Store))
	_, err := c.Store.DB.ExecContext(ctx, `
		INSERT INTO most_gphotos_photo (id,photo_key,title,taken_ts,updated_ts,city,lat1,lon1,local_uri)
		VALUES (1,'fixture-photo','Fixture photo',200,500,'Ottawa',45.4,-75.7,'content://fixture/photo');
	`)
	must(err)
	profile, err := c.Store.CreateProfile(ctx, "Fixture work", "", "")
	must(err)
	must(c.Store.SetAccountMember(ctx, profile.ID, gphotos.AccountID, true))
	readCells := func(profileID string) []gphotos.MapCell {
		t.Helper()
		var result struct{ Cells []gphotos.MapCell }
		must(json.Unmarshal(call(t, c, "gphotos.map_cells", map[string]any{
			"profile_id": profileID, "zoom": 5, "south": 20, "north": 65, "west": -100, "east": -40,
		}), &result))
		return result.Cells
	}
	readPhotos := func(profileID string, cell string) ([]gphotos.PersonPhoto, int) {
		t.Helper()
		var result struct {
			Photos []gphotos.PersonPhoto
			Total  int
		}
		must(json.Unmarshal(call(t, c, "gphotos.map_photos", map[string]any{
			"profile_id": profileID, "cell": cell,
		}), &result))
		return result.Photos, result.Total
	}
	allowed := readCells(profile.ID)
	if len(allowed) != 1 || allowed[0].Count != 1 || allowed[0].Key == "" {
		t.Fatalf("authorized account did not populate its photo cell: %+v", allowed)
	}
	knownCell := allowed[0].Key
	if photos, total := readPhotos(profile.ID, knownCell); len(photos) != 1 || total != 1 || photos[0].ID != 1 {
		t.Fatalf("authorized photo cell did not resolve its contents: %+v total=%d", photos, total)
	}
	denied := func(profileID string) {
		t.Helper()
		if len(readCells(profileID)) != 0 {
			t.Fatal("excluded viewport returned a cached cell")
		}
		for _, cell := range []string{knownCell, ""} {
			if photos, total := readPhotos(profileID, cell); len(photos) != 0 || total != 0 {
				t.Fatal("excluded map request exposed photo rows or their count")
			}
		}
	}
	denied("")
	denied("fixture-unknown")
	must(c.Store.SetAccountMember(ctx, profile.ID, gphotos.AccountID, false))
	denied(profile.ID)
	if photos, total := readPhotos(store.EverythingProfile, ""); len(photos) != 1 || total != 1 {
		t.Fatal("explicit All lost access to the saved photo")
	}
	must(c.graph.SetSourceOn(ctx, graph.SourceGPhotos, false))
	denied(store.EverythingProfile)
}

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
	search := func(profile string) []mapPersonMatch {
		t.Helper()
		var result struct {
			People []mapPersonMatch `json:"people"`
		}
		err := json.Unmarshal(call(t, c, "graph.map.search_people", map[string]any{"query": "Unusual Alias", "profile_id": profile}), &result)
		if err != nil {
			t.Fatal(err)
		}
		return result.People
	}
	if matches := search(""); len(matches) != 1 || matches[0].PersonID != personID || matches[0].Place != "" ||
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
	profile, err := c.Store.CreateProfile(c.ctx, "Restricted", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SetPersonMember(c.ctx, profile.ID, personID, true); err != nil {
		t.Fatal(err)
	}
	if matches := search(profile.ID); len(matches) != 0 {
		t.Fatalf("an excluded photo-only contact still supplied a search point: %+v", matches)
	}
	if err = c.graph.HidePerson(c.ctx, personID); err != nil {
		t.Fatal(err)
	}
	if matches := search(""); len(matches) != 0 {
		t.Fatalf("hidden identities still map-searchable: %+v", matches)
	}
}

func TestMapPlacePhotosUsesOnlyTheContactsContributingCityGroup(t *testing.T) {
	c, _ := newBareCore(t)
	identity, _, err := c.Store.EnsureIdentity(c.ctx, "gphotos", "alice example", "")
	if err != nil {
		t.Fatal(err)
	}
	alias, _, err := c.Store.EnsureIdentity(c.ctx, "github", "fictional-place-photo-alias", "")
	if err != nil {
		t.Fatal(err)
	}
	personID, _, err := c.people.Merge(c.ctx, nil, []int64{identity, alias})
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`INSERT INTO most_gphotos_photo (id, photo_key, title, taken_ts, city, updated_ts, local_uri)
          VALUES (1, 'fixture-1', 'Example one', 100, 'Ottawa', 100, 'fixture/one'),
                 (2, 'fixture-2', 'Example two', 200, 'Toronto', 200, 'fixture/two'),
                 (3, 'fixture-3', 'Example three', 300, 'Ottawa', 300, 'fixture/three'),
                 (4, 'fixture-4', 'Example four', 400, 'ottawa', 400, 'fixture/four'),
                 (5, 'fixture-5', 'Example five', 500, 'Ottawa', 500, '')`,
		`INSERT INTO most_gphotos_tag (photo_id, name_key)
          VALUES (1, 'alice example'), (2, 'alice example'), (3, 'bob example'), (4, 'alice example'), (5, 'alice example')`,
	} {
		if _, err = c.Store.DB.ExecContext(c.ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	if err = c.graph.SetPhotoHome(c.ctx, personID, "Ottawa", true); err != nil {
		t.Fatal(err)
	}
	_, places, err := c.graph.FocusMapPerson(c.ctx, personID)
	if err != nil || len(places) != 1 || !places[0].HasPhotoEvidence {
		t.Fatalf("expected scoped photo provenance: %+v %v", places, err)
	}
	placeID := places[0].ID
	var result struct {
		Photos []gphotos.PersonPhoto `json:"photos"`
	}
	if err = json.Unmarshal(call(t, c, "graph.map.place_photos", map[string]any{"person_id": personID, "place_id": placeID}), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Photos) != 1 || result.Photos[0].ID != 1 {
		t.Fatalf("expected only photo 1, got %+v", result.Photos)
	}
	if _, err = c.Store.DB.ExecContext(c.ctx, `DELETE FROM most_gphotos_tag WHERE photo_id = 1`); err != nil {
		t.Fatal(err)
	}
	photos, err := c.mapPlacePhotos(personID, placeID, "")
	if err != nil || len(photos) != 0 {
		t.Fatalf("removed evidence must not be replaced by unrelated photos: %+v %v", photos, err)
	}
}

func TestMapPersonAndPlacePhotosClearWhenTheProfileLosesPhotoAccess(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	const contactAccount = "linkedin:fixture-work"
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(gphotos.EnsureAccount(ctx, c.Store))
	photoIdentity, _, err := c.Store.EnsureIdentity(ctx, gphotos.Network, "alice fixture", "")
	must(err)
	contactIdentity, _, err := c.Store.EnsureIdentity(ctx, "linkedin", "fixture-alias", "")
	must(err)
	must(c.Store.UpsertAccount(ctx, &store.Account{
		ID: contactAccount, Network: "linkedin", Kind: "chat", State: "CONNECTED",
	}))
	must(c.Store.AddIdentitySource(ctx, contactIdentity, contactAccount, store.OriginDirectory, "connection", 1))
	must(c.Store.SetIdentityName(ctx, contactIdentity, "Alice Fixture"))
	must(c.Store.SetIdentityExtraField(ctx, contactIdentity, "location", "Toronto, Canada"))
	personID, _, err := c.people.Merge(ctx, nil, []int64{photoIdentity, contactIdentity})
	must(err)
	_, err = c.Store.DB.ExecContext(ctx, `
		INSERT INTO most_gphotos_photo (id,photo_key,title,taken_ts,updated_ts,city,lat1,lon1,local_uri)
		VALUES (1,'fixture-ottawa','Fixture photo',200,500,'Ottawa',45.4,-75.7,'content://fixture/photo');
		INSERT INTO most_gphotos_tag (photo_id,name_key) VALUES (1,'alice fixture');
	`)
	must(err)
	must(c.graph.SetPhotoHome(ctx, personID, "Ottawa", true))
	location, err := c.graph.PersonLocation(ctx, personID)
	must(err)
	if location == nil || location.Kind != graph.LocPhotoAccepted {
		t.Fatal("the synthetic contact has no photo-derived candidate")
	}
	_, err = c.graph.SetPersonLocation(ctx, graph.LocationPick{PersonID: personID, Key: location.Key})
	must(err)
	profile, err := c.Store.CreateProfile(ctx, "Fixture work", "", "")
	must(err)
	must(c.Store.SetAccountMember(ctx, profile.ID, contactAccount, true))
	must(c.Store.SetAccountMember(ctx, profile.ID, gphotos.AccountID, true))
	focus := func() mapFocusResult {
		t.Helper()
		var result mapFocusResult
		must(json.Unmarshal(call(t, c, "graph.map.person", map[string]any{
			"person_id": personID, "profile_id": profile.ID,
		}), &result))
		return result
	}
	before := focus()
	if before.PhotoTotal != 1 || before.Bounds == nil || len(before.Photos) != 1 ||
		len(before.Places) < 2 || before.Places[0].City != "Ottawa" || !before.Places[0].HasPhotoEvidence {
		t.Fatalf("missing authorized photos and ordinary place: %+v", before)
	}
	place := before.Places[0].ID
	evidence := func() []gphotos.PersonPhoto {
		t.Helper()
		var result struct{ Photos []gphotos.PersonPhoto }
		must(json.Unmarshal(call(t, c, "graph.map.place_photos", map[string]any{
			"person_id": personID, "profile_id": profile.ID, "place_id": place,
		}), &result))
		return result.Photos
	}
	if photos := evidence(); len(photos) != 1 || photos[0].ID != 1 {
		t.Fatalf("missing permitted place evidence: %+v", photos)
	}
	checkRedacted := func() {
		t.Helper()
		after := focus()
		if after.Name == "" || after.PhotoTotal != 0 || after.Bounds != nil || len(after.Photos) != 0 ||
			len(after.Places) != 1 || after.Places[0].City != "Toronto" || after.Places[0].HasPhotoEvidence {
			t.Fatalf("profile did not preserve only permitted contact data: %+v", after)
		}
		if photos := evidence(); len(photos) != 0 {
			t.Fatal("the previously valid place ID exposed photos after revocation")
		}
	}
	must(c.Store.SetAccountMember(ctx, profile.ID, gphotos.AccountID, false))
	checkRedacted()
	must(c.Store.SetAccountMember(ctx, profile.ID, gphotos.AccountID, true))
	must(c.graph.SetSourceOn(ctx, graph.SourceGPhotos, false))
	checkRedacted()
}
