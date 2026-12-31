package graph

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"most/core/graph/geo"
)

// MapAddressSource describes the exact contact card that recorded a postal address.
type MapAddressSource struct {
	ID           string `json:"id"`
	Source       string `json:"source"`
	Label        string `json:"label"`
	CardName     string `json:"card_name,omitempty"`
	AddressLabel string `json:"address_label,omitempty"`
}

func mapAddressSources(c *claim, in *LocationInput) []MapAddressSource {
	var out []MapAddressSource
	for i, source := range c.sources {
		ref, account := c.refs[i], c.accounts[i]
		if source != SourceContacts || ref != c.subject || in.contactAccounts != nil && !in.contactAccounts[account] {
			continue
		}
		network, _, _ := strings.Cut(ref, "/")
		label := "Contact"
		switch network {
		case "androidcontacts":
			label = "Phone contact"
		case "maccontacts":
			label = "Mac contact"
		}
		addressLabel := c.qual("label")
		entry := MapAddressSource{ID: AddressKey(account + "\n" + ref + "\n" + addressLabel), Source: network,
			Label: label, CardName: in.people.name[ref], AddressLabel: addressLabel}
		if !slices.Contains(out, entry) {
			out = append(out, entry)
		}
	}
	return out
}

func mapAddressPlaceID(place LocationPlace) string {
	address := NormalizeAddress(place.Address)
	parts := strings.Split(address, ", ")
	hasCountry := slices.ContainsFunc(parts, func(part string) bool {
		return geo.CountryCode(part) == place.Country
	})
	hasCity := place.City == "" || slices.ContainsFunc(parts, func(part string) bool {
		return geo.Fold(part) == geo.Fold(place.City)
	})
	if !hasCountry || !hasCity {
		address += fmt.Sprintf(", %s, %s, %s", place.City, place.Region, place.Country)
	}
	return "address:" + AddressKey(address)
}

func mapMarkersForPerson(person MapPerson, addresses []LocationCandidate) []MapMarker {
	markers := []MapMarker{markerFromPerson(person)}
	if len(addresses) == 0 {
		return markers
	}
	points := map[string]MapMarker{}
	for _, address := range addresses {
		place := address.Place
		if !validMapPoint(place.Lat, place.Lon) {
			continue
		}
		id := mapAddressPlaceID(place)
		marker := MapMarker{ID: person.ID, MarkerID: fmt.Sprintf("%d:%s", person.ID, id), PlaceID: id,
			Name: person.Name, Avatar: person.Avatar, Lat: place.Lat, Lon: place.Lon,
			City: place.Label, Country: place.Country, Tier: TierOf(address.Certainty), Precision: address.Precision}
		if address.Precision == PrecisionExact && validMapPoint(place.ExactLat, place.ExactLon) {
			marker.Exact, marker.ExactLat, marker.ExactLon = true, place.ExactLat, place.ExactLon
		}
		if stored, ok := points[id]; !ok || !stored.Exact && marker.Exact {
			points[id] = marker
		}
	}
	for _, marker := range points {
		markers = append(markers, marker)
	}
	slices.SortFunc(markers[1:], func(a, b MapMarker) int { return cmp.Compare(a.PlaceID, b.PlaceID) })
	return markers
}
