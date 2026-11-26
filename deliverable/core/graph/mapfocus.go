package graph

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// PersonMapPlace is one current home or alternative shown when a person is selected.
type PersonMapPlace struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	City        string   `json:"city,omitempty"`
	Region      string   `json:"region,omitempty"`
	Country     string   `json:"country,omitempty"`
	Address     string   `json:"address,omitempty"`
	Lat         float64  `json:"lat"`
	Lon         float64  `json:"lon"`
	CoarseLat   *float64 `json:"coarse_lat,omitempty"`
	CoarseLon   *float64 `json:"coarse_lon,omitempty"`
	Precision   string   `json:"precision"`
	Approximate bool     `json:"approximate"`
	Tier        string   `json:"tier"`
	Source      string   `json:"source"`
	Evidence    string   `json:"evidence"`
	TS          int64    `json:"ts,omitempty"`
	Primary     bool     `json:"primary"`
}

// FocusMapPerson loads locations only for a deliberately opened profile. The regular Map keeps
// one location per person, and still applies the automatic discovery filter.
func (g *Graph) FocusMapPerson(ctx context.Context, id int64) (*Person, []PersonMapPlace, error) {
	places := []PersonMapPlace{}
	if g.State() != StateOn || id <= 0 {
		return nil, places, nil
	}
	hidden, err := g.hiddenAnchors(ctx)
	if err != nil {
		return nil, nil, err
	}
	in, err := g.placeablePersons(ctx, hidden, id)
	if err != nil {
		return nil, nil, err
	}
	p := in.Persons[id]
	if p == nil {
		return nil, places, nil
	}
	var addresses []LocationCandidate
	candidates := g.locationCandidatesWithAddresses(ctx, in, &addresses)
	choice, err := g.focusMapChoice(ctx, p)
	if err != nil {
		return nil, nil, err
	}
	loc := applyChoice(id, combineLocation(id, candidates[id]), choice)
	return p, focusedMapPlaces(loc, addresses), nil
}

// FocusMapPeople keeps existing Map eligibility, including the suppression of automatic
// discovery. Photo-only results are filtered by the caller against the actual linked photo index.
func (g *Graph) FocusMapPeople(ctx context.Context, ids []int64) (map[int64]*Person, error) {
	if len(ids) == 0 || g.State() != StateOn {
		return nil, nil
	}
	hidden, err := g.hiddenAnchors(ctx)
	if err != nil {
		return nil, err
	}
	in, err := g.placeablePersons(ctx, hidden, ids...)
	if err != nil {
		return nil, err
	}
	for id := range g.DiscoveryHidden(ctx) {
		delete(in.Persons, id)
	}
	return in.Persons, nil
}

func (g *Graph) focusMapChoice(ctx context.Context, p *Person) (*locationChoice, error) {
	db, err := g.conn(false)
	if err != nil {
		return nil, err
	}
	args := []any{OpLocation}
	for _, anchor := range p.anchors {
		args = append(args, anchor)
	}
	var raw string
	err = db.QueryRowContext(ctx, `SELECT args FROM g_user_op WHERE kind = ? AND EXISTS (
		SELECT 1 FROM json_each(CASE WHEN json_valid(args) THEN args ELSE '{}' END, '$.identities')
		WHERE value IN (`+placeholders(len(p.anchors))+`)) ORDER BY op_id DESC LIMIT 1`, args...).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var choice locationChoice
	if err = json.Unmarshal([]byte(raw), &choice); err != nil {
		return nil, err
	}
	return &choice, nil
}

func focusedMapPlaces(loc *PersonLocation, addresses []LocationCandidate) []PersonMapPlace {
	places := []PersonMapPlace{}
	if loc == nil {
		return places
	}
	seen := map[string]bool{}
	add := func(place LocationPlace, precision, kind, tier, source, evidence string, ts int64, primary bool) {
		address := NormalizeAddress(place.Address)
		id := "place:" + AddressKey(placeKey(precision, place))
		if address != "" {
			id = "address:" + AddressKey(address)
		}
		if seen[id] {
			return
		}
		out := PersonMapPlace{ID: id, Label: place.Label, City: place.City, Region: place.Region, Country: place.Country,
			Address: place.Address, Lat: place.Lat, Lon: place.Lon, Precision: precision, Approximate: true,
			Tier: tier, Source: source, Evidence: evidence, TS: ts, Primary: primary}
		if precision == PrecisionExact {
			if kind != LocCard || !validMapPoint(place.ExactLat, place.ExactLon) {
				return
			}
			out.Lat, out.Lon, out.Approximate = place.ExactLat, place.ExactLon, false
			if validMapPoint(place.Lat, place.Lon) {
				out.CoarseLat, out.CoarseLon = &place.Lat, &place.Lon
			}
		}
		if !validMapPoint(out.Lat, out.Lon) || strings.TrimSpace(out.Label) == "" {
			return
		}
		seen[id] = true
		places = append(places, out)
	}
	var ts int64
	for _, c := range loc.Candidates {
		if c.Key == loc.Key {
			ts = c.TS
			break
		}
	}
	add(loc.Place, loc.Precision, loc.Kind, loc.Tier, loc.Source, loc.Evidence, ts, true)
	for _, c := range loc.Candidates {
		if c.Kind == LocCard {
			add(c.Place, c.Precision, c.Kind, c.Tier, c.Source, c.Evidence, c.TS, false)
		}
	}
	// The location combiner groups same-city cards for scoring. A focus keeps every address.
	for _, c := range addresses {
		add(c.Place, c.Precision, c.Kind, TierOf(c.Certainty), c.Source, c.Evidence, c.TS, false)
	}
	for _, c := range loc.Candidates {
		if c.Kind != LocCard {
			add(c.Place, c.Precision, c.Kind, c.Tier, c.Source, c.Evidence, c.TS, false)
		}
	}
	return places
}

func validMapPoint(lat, lon float64) bool {
	return lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180 && (lat != 0 || lon != 0)
}
