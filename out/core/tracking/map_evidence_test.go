package tracking

import (
	"fmt"
	"testing"
)

func TestMapTrackingStructuredEvidence(t *testing.T) {
	fixtures := []struct {
		kind string
		html string
	}{
		{KindDelivery, `{"@type":"ParcelDelivery","trackingNumber":"1Z999AA10123456784","carrier":{"name":"UPS"},
			"originAddress":{"streetAddress":"1 Example Road","geo":{"latitude":45,"longitude":-75}},
			"deliveryAddress":{"streetAddress":"2 Example Road","geo":{"latitude":46,"longitude":-76}},
			"deliveryStatus":{"name":"In transit","location":{"geo":{"latitude":45.5,"longitude":-75.5}}},
			"recipient":{"email":"alice@example.com"}}`},
		{KindRide, `{"@type":"TaxiReservation","reservationNumber":"EX12345","provider":{"name":"Uber"},
			"pickupTime":"2026-12-12T10:00:00-05:00","pickupLocation":{"geo":{"latitude":45,"longitude":-75}},
			"dropoffLocation":{"geo":{"latitude":"46","longitude":"-76"}},"underName":{"email":"alice@example.com"}}`},
		{KindLodging, `{"@type":"LodgingReservation","reservationNumber":"EX12346",
			"checkinDate":"2026-12-12","checkoutDate":"2026-12-14","underName":{"email":"mailto:Alice@Example.com"},
			"reservationFor":{"name":"Example Stay","geo":{"latitude":45,"longitude":-75}}}`},
		{KindFlight, `{"@type":"FlightReservation","reservationNumber":"EX12347","underName":{"email":"alice@example.com"},
			"reservationFor":{"flightNumber":"856","airline":{"iataCode":"AC"},"departureTime":"2026-12-12T10:00:00-05:00",
				"departureAirport":{"iataCode":"YYZ"},"arrivalAirport":{"iataCode":"LHR"}}}`},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.kind, func(t *testing.T) {
			body := fmt.Sprintf(`<script type="application/ld+json">{"@context":"https://schema.org","@graph":[%s]}</script>`, fixture.html)
			in := Input{Network: "gmail", TS: msgTime(), Zone: toronto, HTML: body, Domain: "airbnb.com"}
			f := Detect(in)
			if len(f) != 1 || f[0].Kind != fixture.kind || f[0].Map == nil || f[0].Map.ActorEmail != "alice@example.com" {
				t.Fatalf("missing typed Map witness: %+v", f)
			}
			switch fixture.kind {
			case KindDelivery:
				if f[0].Map.Origin.Point == nil || f[0].Map.Destination.Point == nil || f[0].Map.Checkpoint.Point == nil {
					t.Fatalf("missing structured parcel places: %+v", f[0].Map)
				}
			case KindRide:
				if f[0].Map.Origin.Point == nil || f[0].Map.Destination.Point == nil {
					t.Fatalf("missing structured ride endpoints: %+v", f[0].Map)
				}
			case KindLodging:
				if f[0].Map.Stay.Point == nil || !f[0].Map.Airbnb {
					t.Fatalf("missing structured stay: %+v", f[0].Map)
				}
			}
			in.Domain = ""
			f = Detect(in)
			if len(f) != 1 || f[0].Map != nil {
				t.Fatalf("unauthenticated message retained Map proof: %+v", f)
			}
		})
	}
}

func TestMapTrackingAirportPoints(t *testing.T) {
	for code, expected := range map[string]MapCoordinate{
		"YYZ": {Lat: 43.675, Lon: -79.6317},
		"LHR": {Lat: 51.47, Lon: -0.46194},
	} {
		point, ok := AirportMapPoint(code)
		if !ok || point.Lat < expected.Lat-0.05 || point.Lat > expected.Lat+0.05 ||
			point.Lon < expected.Lon-0.05 || point.Lon > expected.Lon+0.05 {
			t.Fatalf("%s resolved to the wrong airport: %+v", code, point)
		}
	}
	if p, ok := AirportMapPoint("ZZZZ"); ok {
		t.Fatalf("unknown airport got a point: %+v", p)
	}
}
