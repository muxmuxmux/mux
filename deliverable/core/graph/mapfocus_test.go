package graph

import (
	"fmt"
	"testing"
)

func TestMapFocusKeepsDistinctAddressesAndHonorsExactOptOut(t *testing.T) {
	f := newFixture(t)
	alice := f.person("Alice Example", "card", "androidcontacts/device/a")
	f.person("Bob Example", "card", "androidcontacts/device/b")
	f.on()
	first, second := "1 Example Lane, Lisbon, Portugal", "2 Example Lane, Lisbon, Portugal"
	f.ingest(ContactCard{NativeID: "device/a", Addresses: []CardAddress{
		{Formatted: first, City: "Lisbon", Country: "Portugal"},
		{Formatted: second, City: "Lisbon", Country: "Portugal"},
	}}, ContactCard{NativeID: "device/b", Addresses: []CardAddress{{City: "Ottawa", Country: "Canada"}}})
	person, places, err := f.g.FocusMapPerson(f.ctx, alice)
	if err != nil || person == nil || len(places) != 2 || !places[0].Primary || !places[0].Approximate ||
		!places[1].Approximate || places[0].ID == places[1].ID || places[0].Source != SourceContacts {
		t.Fatalf("two distinct, approximate addresses for the selected person: %+v %v", places, err)
	}
	secondID := "address:" + AddressKey(second)
	if err = f.g.AnswerGeocode(f.ctx, true); err != nil {
		t.Fatal(err)
	}
	// This test point is synthetic and does not correspond to the fixture's address.
	const testLat, testLon = 1.2345, -3.4567
	if err = f.g.GeocodePut(f.ctx, []GeocodeResult{{Key: AddressKey(second), Found: true, Lat: testLat, Lon: testLon}}); err != nil {
		t.Fatal(err)
	}
	loc, err := f.g.PersonLocation(f.ctx, alice)
	if err != nil || loc == nil || loc.Precision != PrecisionExact {
		t.Fatalf("eligible cached geocode was not preferred: %+v %v", loc, err)
	}
	if _, err = f.g.SetPersonLocation(f.ctx, LocationPick{PersonID: alice, Key: loc.Key}); err != nil {
		t.Fatal(err)
	}
	_, places, err = f.g.FocusMapPerson(f.ctx, alice)
	if err != nil || len(places) != 2 || places[0].ID != secondID || places[0].Approximate ||
		places[0].Lat != testLat || places[0].CoarseLat == nil || places[0].Evidence == "" {
		t.Fatalf("exact primary and original opaque marker ID: %+v %v", places, err)
	}
	world, err := f.g.Map(f.ctx)
	if err != nil || !world.People[fmt.Sprint(alice)].Exact {
		t.Fatalf("expected one default Map point before opt-out: %+v %v", world, err)
	}
	if err = f.g.SetSourceOn(f.ctx, SourceGeocode, false); err != nil {
		t.Fatal(err)
	}
	_, places, err = f.g.FocusMapPerson(f.ctx, alice)
	if err != nil || len(places) != 2 || places[0].ID != secondID || !places[0].Approximate ||
		places[0].Precision != PrecisionCity || places[0].Lat == testLat {
		t.Fatalf("saved choice leaked a stale street point: %+v %v", places, err)
	}
	world, err = f.g.Map(f.ctx)
	if err != nil || world.People[fmt.Sprint(alice)].Exact || world.People[fmt.Sprint(alice)].ExactLat != 0 {
		t.Fatalf("default Map kept an exact point after opt-out: %+v %v", world, err)
	}
	if err = f.g.HidePerson(f.ctx, alice); err != nil {
		t.Fatal(err)
	}
	person, places, err = f.g.FocusMapPerson(f.ctx, alice)
	if err != nil || person != nil || len(places) != 0 {
		t.Fatalf("a hidden person has a Map projection: %+v %v", places, err)
	}
}
