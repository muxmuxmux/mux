package tracking

import (
	"math"
	"net/mail"
	"strconv"
	"strings"
)

// MapEvidence is the additional location and subject evidence supplied by one authenticated
// confirmation. It stays with that finding so a profile can check its original before use.
type MapEvidence struct {
	Origin      MapPlace `json:"origin,omitzero"`
	Destination MapPlace `json:"destination,omitzero"`
	Checkpoint  MapPlace `json:"checkpoint,omitzero"`
	Stay        MapPlace `json:"stay,omitzero"`
	ActorEmail  string   `json:"actor_email,omitempty"`
	Airbnb      bool     `json:"airbnb,omitempty"`
}

type MapPlace struct {
	Address string         `json:"address,omitempty"`
	Point   *MapCoordinate `json:"point,omitempty"`
}

type MapCoordinate struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

func (p MapCoordinate) Valid() bool {
	return !math.IsNaN(p.Lat) && !math.IsNaN(p.Lon) && p.Lat >= -90 && p.Lat <= 90 &&
		p.Lon >= -180 && p.Lon <= 180 && (p.Lat != 0 || p.Lon != 0)
}

func mapEvidence(e MapEvidence) *MapEvidence {
	if e == (MapEvidence{}) {
		return nil
	}
	return &e
}

func mapPlace(place map[string]any) MapPlace {
	if place == nil {
		return MapPlace{}
	}
	p := mapPostalAddress(obj(place, "address"))
	if p.Address == "" {
		if address, ok := place["address"].(string); ok && len(address) <= 350 {
			p.Address = strings.TrimSpace(address)
		}
	}
	if isType(place, "PostalAddress") {
		p = mapPostalAddress(place)
	}
	if point := mapCoordinate(obj(place, "geo")); point != nil {
		p.Point = point
	}
	return p
}

func mapPostalAddress(place map[string]any) MapPlace {
	if place == nil {
		return MapPlace{}
	}
	// Street, locality and postal context are address fields. The address holder's name and any
	// phone number or access instructions do not belong in a lookup.
	parts := make([]string, 0, 5)
	for _, key := range []string{"streetAddress", "addressLocality", "addressRegion", "postalCode", "addressCountry"} {
		if part := str(place, key); part != "" {
			parts = append(parts, part)
		}
	}
	address := strings.Join(parts, ", ")
	if len(address) > 350 {
		address = ""
	}
	return MapPlace{Address: address, Point: mapCoordinate(obj(place, "geo"))}
}

func mapCoordinate(geo map[string]any) *MapCoordinate {
	lat, latErr := strconv.ParseFloat(str(geo, "latitude"), 64)
	lon, lonErr := strconv.ParseFloat(str(geo, "longitude"), 64)
	p := MapCoordinate{Lat: lat, Lon: lon}
	if latErr != nil || lonErr != nil || !p.Valid() {
		return nil
	}
	return &p
}

func mapRoleEmail(person map[string]any) string {
	email := strings.TrimSpace(strings.TrimPrefix(str(person, "email"), "mailto:"))
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > 254 {
		return ""
	}
	return strings.ToLower(email)
}
