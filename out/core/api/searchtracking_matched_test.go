package api

import (
	"testing"

	"most/core/people"
	trk "most/core/tracking"
)

// Matched names the field that matched only when the title does not already show it (views.md
// "Hub search"): a place or carrier written in the title in another case is not repeated.
func TestMatchTrackingOmitsAMatchTheTitleShows(t *testing.T) {
	flight := trk.Details{Kind: trk.KindFlight, Airline: "AC", AirlineName: "Air Canada", Number: "856", PNR: "QX7Z2K",
		From: trk.Place{Code: "YYZ"}, To: trk.Place{Code: "LHR"}}
	title := "✈️ AC 856 YYZ→LHR · Fri 12 Dec"
	for _, tc := range []struct{ query, want string }{
		{"lhr", ""},          // the airport code is in the title
		{"LHR", ""},          //
		{"london", "London"}, // the city is not
	} {
		m, _, matched := matchTracking(&flight, title, people.Fold(tc.query), tc.query)
		if m == 0 || matched != tc.want {
			t.Errorf("%q: match %v, matched %q, want %q", tc.query, m, matched, tc.want)
		}
	}
	parcel := trk.Details{Kind: trk.KindDelivery, Store: "Example Shop", Parcels: []trk.Parcel{{Carrier: "UPS", Number: "1Z999AA10123456784"}}}
	if m, _, matched := matchTracking(&parcel, "📦 Example Shop via UPS", "ups", "ups"); m == 0 || matched != "" {
		t.Errorf("carrier in the title: match %v, matched %q", m, matched)
	}
	if m, _, matched := matchTracking(&parcel, "📦 Example Shop: Wool socks", "ups", "ups"); m == 0 || matched != "UPS" {
		t.Errorf("carrier not in the title: match %v, matched %q", m, matched)
	}
	// An exact code is always named.
	if _, _, matched := matchTracking(&flight, title, "qx7z2k", "qx7z2k"); matched != "QX7Z2K" {
		t.Errorf("exact code: matched %q", matched)
	}
}
