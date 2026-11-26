package graph

import (
	"context"
	"errors"
)

var errMapProjectionChanged = errors.New("map projection changed")

// MapSettings contains the independent, inexpensive settings needed to open the viewport.
type MapSettings struct {
	State     string        `json:"state"`
	MyCity    *City         `json:"my_city,omitempty"`
	Geocode   GeocodeStatus `json:"geocode"`
	PhotosOn  bool          `json:"photos_on"`
	GuessesOn bool          `json:"guesses_on"`
}

func (g *Graph) MapSettings(ctx context.Context) MapSettings {
	out := MapSettings{State: g.State()}
	if out.State == StateOn {
		out.MyCity, out.PhotosOn, out.GuessesOn = g.MyCity(ctx), g.MapPhotosOn(ctx), g.MapGuessesOn(ctx)
		out.Geocode = g.mapGeocodePreferences(ctx)
	}
	return out
}

// MapMarker carries only display fields for the interactive map, including its gated point.
type MapMarker struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	Avatar    string  `json:"avatar,omitempty"`
	Lat       float64 `json:"lat"`
	Lon       float64 `json:"lon"`
	City      string  `json:"city,omitempty"`
	Country   string  `json:"country,omitempty"`
	Inferred  bool    `json:"inferred,omitempty"`
	Tier      string  `json:"tier"`
	Precision string  `json:"precision"`
	Exact     bool    `json:"exact,omitempty"`
	ExactLat  float64 `json:"exact_lat,omitempty"`
	ExactLon  float64 `json:"exact_lon,omitempty"`
}

func markerFromPerson(p MapPerson) MapMarker {
	return MapMarker{ID: p.ID, Name: p.Name, Avatar: p.Avatar, Lat: p.Lat, Lon: p.Lon,
		City: p.City, Country: p.Country, Inferred: p.Inferred, Tier: p.Tier, Precision: p.Precision,
		Exact: p.Exact, ExactLat: p.ExactLat, ExactLon: p.ExactLon}
}

type MapMarkerBounds struct {
	South          float64 `json:"south"`
	North          float64 `json:"north"`
	West           float64 `json:"west"`
	East           float64 `json:"east"`
	Exact          bool    `json:"exact"`
	IncludeGuesses bool    `json:"include_guesses"`
}

func (b MapMarkerBounds) contains(m MapMarker) bool {
	lat, lon := m.Lat, m.Lon
	if b.Exact && m.Exact {
		lat, lon = m.ExactLat, m.ExactLon
	}
	if lat < b.South || lat > b.North {
		return false
	}
	if b.West > b.East {
		return lon >= b.West || lon <= b.East
	}
	return lon >= b.West && lon <= b.East
}

type MapMarkerQuery struct {
	Bounds   *MapMarkerBounds `json:"bounds,omitempty"`
	Revision int64            `json:"revision"`
	Offset   int              `json:"offset"`
	Limit    int              `json:"limit"`
}

type MapMarkerPage struct {
	State    string      `json:"state"`
	Revision int64       `json:"revision"`
	Next     *int        `json:"next"`
	Restart  bool        `json:"restart,omitempty"`
	Markers  []MapMarker `json:"markers"`
}

// MapMarkers pages a single generation of the existing map cache. The optional opening
// viewport batch is a preview; its IDs also occur in the full, ID-ordered traversal.
func (g *Graph) MapMarkers(ctx context.Context, q MapMarkerQuery) (MapMarkerPage, error) {
	res, err := g.mapProjection(ctx, false)
	if errors.Is(err, errMapProjectionChanged) {
		return MapMarkerPage{Restart: true}, nil
	}
	if err != nil {
		return MapMarkerPage{}, err
	}
	page := MapMarkerPage{State: res.State, Revision: res.revision, Markers: []MapMarker{}}
	if res.State != StateOn {
		return page, nil
	}
	if q.Revision != 0 && q.Revision != res.revision {
		page.Restart = true
		return page, nil
	}
	limit := min(q.Limit, 1024)
	if limit <= 0 {
		limit = 128
	}
	if q.Revision == 0 && q.Bounds != nil && len(res.markers) > limit {
		for _, marker := range res.markers {
			if (q.Bounds.IncludeGuesses || marker.Tier != TierGuess) && q.Bounds.contains(marker) {
				page.Markers = append(page.Markers, marker)
				if len(page.Markers) == limit {
					break
				}
			}
		}
		if len(page.Markers) > 0 {
			next := 0
			page.Next = &next
			return page, nil
		}
	}
	start := min(max(q.Offset, 0), len(res.markers))
	end := min(start+limit, len(res.markers))
	page.Markers = res.markers[start:end]
	if end < len(res.markers) {
		page.Next = &end
	}
	return page, nil
}
