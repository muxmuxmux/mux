package store

import (
	"testing"

	trk "most/core/tracking"
)

func TestMapTrackingRetainsVerifiedRidePointOnlyForRepeatedAddress(t *testing.T) {
	oldSource := MapTrackingSource{ConversationID: 1, ItemID: 2}
	newSource := MapTrackingSource{ConversationID: 1, ItemID: 3}
	places := make(map[string]MapTrackingPlace)
	const address = "200 Example Road, Fixture City"
	point := &trk.MapCoordinate{Lat: 43, Lon: -79}
	original := trk.Finding{Details: trk.Details{Kind: trk.KindRide},
		Map: &trk.MapEvidence{Destination: trk.MapPlace{Address: address, Point: point}}}
	mapTrackingPlaces(places, original, oldSource)

	update := trk.Finding{Details: trk.Details{Kind: trk.KindRide, To: trk.Place{Name: "200 example road, fixture city"}}}
	mapTrackingPlaces(places, update, newSource)
	if place := places["destination"]; place.Point != point || place.Source != oldSource {
		t.Fatalf("same address lost the point or its original witness: %+v", place)
	}
	update.To.Name = "201 Example Road, Fixture City"
	mapTrackingPlaces(places, update, newSource)
	if place := places["destination"]; place.Point != nil || place.Source != newSource || place.Address != update.To.Name {
		t.Fatalf("a different address inherited a coordinate or witness: %+v", place)
	}
	if _, ok := places["origin"]; ok {
		t.Fatal("destination evidence cannot supply an origin")
	}
}
