package graph

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"most/core/store"
)

func TestMapContactAddressesShareOnePinWithEachCardSource(t *testing.T) {
	f := newFixture(t)
	alice := f.person("Alice Example", "card", "androidcontacts/device/a", "maccontacts/device/alice")
	f.on()
	work := CardAddress{Formatted: "1 Example Lane, Lisbon, Portugal", City: "Lisbon", Country: "Portugal", Label: "Work"}
	home := CardAddress{Formatted: "2 Example Lane, Ottawa, Canada", City: "Ottawa", Country: "Canada", Label: "Home"}
	f.ingest(ContactCard{NativeID: "device/a", Addresses: []CardAddress{work, home}})
	studio := work
	studio.Label = "Studio"
	if _, err := f.g.IngestCards(f.ctx, "maccontacts", "maccontacts:device",
		[]ContactCard{{NativeID: "device/alice", Addresses: []CardAddress{studio}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.DB.Exec(`UPDATE most_identity SET display_name = 'Alice at work' WHERE network = 'maccontacts'`); err != nil {
		t.Fatal(err)
	}
	legacy, err := f.g.MapMarkers(f.ctx, MapMarkerQuery{})
	if err != nil || len(legacy.Markers) != 1 || legacy.Markers[0].PlaceID != "" {
		t.Fatalf("legacy marker result: %+v %v", legacy, err)
	}
	page, err := f.g.MapMarkers(f.ctx, MapMarkerQuery{IncludeContactAddresses: true, Limit: 2})
	if err != nil || len(page.Markers) != 2 || page.Next == nil {
		t.Fatalf("first address page: %+v %v", page, err)
	}
	second, err := f.g.MapMarkers(f.ctx, MapMarkerQuery{IncludeContactAddresses: true, Revision: page.Revision, Offset: *page.Next, Limit: 2})
	if err != nil || second.Restart || len(second.Markers) != 1 || second.Next != nil {
		t.Fatalf("second address page: %+v %v", second, err)
	}
	markers := append(slices.Clone(page.Markers), second.Markers...)
	a, b := markers[1], markers[2]
	if a.ID != alice || b.ID != alice || a.MarkerID == b.MarkerID || a.PlaceID == b.PlaceID ||
		a.Lat == b.Lat || a.Exact || b.Exact {
		t.Fatalf("distinct coarse address markers for the same person: %+v", markers)
	}
	wire, err := json.Marshal(markers)
	if err != nil || strings.Contains(string(wire), "Example Lane") || strings.Contains(string(wire), studio.Label) {
		t.Fatalf("marker lookups must leave raw addresses and source labels for focus: %s %v", wire, err)
	}
	_, places, err := f.g.FocusMapPerson(f.ctx, alice)
	if err != nil || len(places) != 2 {
		t.Fatalf("focused addresses: %+v %v", places, err)
	}
	for _, marker := range markers[1:] {
		index := slices.IndexFunc(places, func(place PersonMapPlace) bool { return place.ID == marker.PlaceID })
		if index < 0 {
			t.Fatalf("marker has no exact focus place: %+v", marker)
		}
		place := places[index]
		want := 1
		if place.Address == work.Formatted {
			want = 2
			source := slices.IndexFunc(place.AddressSources, func(source MapAddressSource) bool {
				return source.Source == "maccontacts" && source.CardName == "Alice at work" && source.AddressLabel == "Studio"
			})
			if source < 0 {
				t.Fatalf("contact name and original label must come from the exact source card: %+v", place)
			}
		}
		if len(place.AddressSources) != want {
			t.Fatalf("expected %d source rows: %+v", want, place)
		}
	}
	if err := f.g.AnswerGeocode(f.ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := f.g.GeocodePut(f.ctx, []GeocodeResult{{Key: AddressKey(work.Formatted), Found: true, Lat: 38.710, Lon: -9.140}}); err != nil {
		t.Fatal(err)
	}
	exact, err := f.g.MapMarkers(f.ctx, MapMarkerQuery{IncludeContactAddresses: true})
	if err != nil || len(exact.Markers) != 3 {
		t.Fatalf("address markers after geocoding: %+v %v", exact, err)
	}
	for i, marker := range markers[1:] {
		if exact.Markers[i+1].MarkerID != marker.MarkerID {
			t.Fatalf("geocoding changed existing marker identity: %+v", exact.Markers)
		}
	}
	if slices.IndexFunc(exact.Markers[1:], func(marker MapMarker) bool { return marker.Exact }) == -1 {
		t.Fatalf("contact address misses cached exact point: %+v", exact.Markers)
	}
}

func TestMapContactAddressVisibilityRefreshesWhenCardOrProfileChanges(t *testing.T) {
	f := newFixture(t)
	alice := f.person("Alice Example", "card", "androidcontacts/device/a", "maccontacts/device/a")
	f.on()
	phone := "androidcontacts:device"
	if err := f.st.UpsertAccount(f.ctx, &store.Account{ID: phone, Network: "androidcontacts", Kind: "contacts", State: "CONNECTED"}); err != nil {
		t.Fatal(err)
	}
	var identity int64
	if err := f.st.DB.QueryRow(`SELECT id FROM most_identity WHERE network = 'androidcontacts'`).Scan(&identity); err != nil {
		t.Fatal(err)
	}
	if err := f.st.AddIdentitySource(f.ctx, identity, phone, "card", "contact", 0); err != nil {
		t.Fatal(err)
	}
	work, err := f.st.CreateProfile(f.ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.st.SetAccountMember(f.ctx, work.ID, phone, true); err != nil {
		t.Fatal(err)
	}
	cards := ContactCard{NativeID: "device/a", Addresses: []CardAddress{
		{Formatted: "1 Example Lane, Lisbon, Portugal", City: "Lisbon", Country: "Portugal", Label: "Work"},
	}}
	f.ingest(cards)
	if _, err = f.g.IngestCards(f.ctx, "maccontacts", "maccontacts:device", []ContactCard{
		{NativeID: "device/a", Addresses: []CardAddress{{City: "Ottawa", Country: "Canada", Label: "Home"}}},
	}); err != nil {
		t.Fatal(err)
	}
	query := MapMarkerQuery{ProfileID: work.ID, IncludeContactAddresses: true}
	first, err := f.g.MapMarkers(f.ctx, query)
	if err != nil || len(first.Markers) != 2 || first.Markers[1].City != "Lisbon" {
		t.Fatalf("only addresses from the profile's account are on the map: %+v %v", first, err)
	}
	_, places, err := f.g.FocusMapPersonInProfile(f.ctx, alice, work.ID)
	if err != nil || len(places) != 1 || len(places[0].AddressSources) != 1 || places[0].AddressSources[0].Source != "androidcontacts" {
		t.Fatalf("focus must share scope with the marker page: %+v %v", places, err)
	}
	f.ingest(ContactCard{NativeID: cards.NativeID})
	removed, err := f.g.MapMarkers(f.ctx, query)
	if err != nil || len(removed.Markers) != 0 || removed.Revision == first.Revision {
		t.Fatalf("removed address survived a card edit: %+v %v", removed, err)
	}
	f.ingest(cards)
	restored, err := f.g.MapMarkers(f.ctx, query)
	if err != nil || len(restored.Markers) != 2 || restored.Markers[1].MarkerID != first.Markers[1].MarkerID {
		t.Fatalf("restored address should retain its marker identity: %+v %v", restored, err)
	}
	before := f.count(`SELECT COUNT(*) FROM g_observation`)
	if result := f.ingest(cards); result.Changed != 0 || f.count(`SELECT COUNT(*) FROM g_observation`) != before {
		t.Fatal("an unchanged current address should not append another snapshot")
	}
	if err = f.st.SetAccountMember(f.ctx, work.ID, phone, false); err != nil {
		t.Fatal(err)
	}
	query.Revision = restored.Revision
	stale, err := f.g.MapMarkers(f.ctx, query)
	if err != nil || !stale.Restart || len(stale.Markers) != 0 {
		t.Fatalf("old pages must restart after a profile grant is removed: %+v %v", stale, err)
	}
	_, places, err = f.g.FocusMapPersonInProfile(f.ctx, alice, work.ID)
	if err != nil || len(places) != 0 {
		t.Fatalf("a stale tap reopened an address outside the profile: %+v %v", places, err)
	}
}
