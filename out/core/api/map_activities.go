package api

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"most/core/graph"
	"most/core/store"
	trk "most/core/tracking"
)

type mapActivityQuery struct {
	ProfileID string `json:"profile_id"`
	MineOnly  bool   `json:"mine_only"`
	Period    string `json:"period"`
	Cursor    string `json:"cursor"`
	ID        string `json:"id"`
}

type mapActivityPage struct {
	Activities []mapActivity `json:"activities"`
	NextCursor string        `json:"next_cursor,omitempty"`
}

type mapActivity struct {
	ID          string                  `json:"id"`
	Kind        string                  `json:"kind"`
	Title       string                  `json:"title"`
	Status      string                  `json:"status"`
	Start       int64                   `json:"start"`
	End         int64                   `json:"end"`
	Owned       bool                    `json:"owned"`
	SourceLabel string                  `json:"source_label"`
	Points      []mapActivityPoint      `json:"points"`
	Source      store.MapTrackingSource `json:"source"`
}

type mapActivityPoint struct {
	trk.MapCoordinate
	Label string `json:"label"`
	Role  string `json:"role"`
}

type mapActivitySource struct {
	Source store.MapTrackingSource `json:"source"`
}

func (q mapActivityQuery) storeQuery() (store.MapTrackingQuery, error) {
	profile := q.ProfileID
	if profile == "" {
		profile = store.GlobalProfile
	}
	p := store.MapTrackingQuery{Profile: profile, MineOnly: q.MineOnly}
	switch q.Period {
	case "", "upcoming_recent":
	case "past":
		p.Past = true
	default:
		return p, errors.New("unknown Map activity period")
	}
	if q.Cursor != "" {
		ts, id, ok := strings.Cut(q.Cursor, ".")
		if !ok {
			return p, errors.New("invalid Map activity cursor")
		}
		p.BeforeTS, p.BeforeID = mapActivityInt(ts), mapActivityInt(id)
		if p.BeforeTS == 0 || p.BeforeID == 0 {
			return p, errors.New("invalid Map activity cursor")
		}
	}
	return p, nil
}

func mapActivityInt(s string) int64 {
	n, err := strconv.ParseInt(s, 36, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func (c *Core) mapActivityAllowed() bool {
	if c.graph.State() != graph.StateOn {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.settings.Incognito
}

func (c *Core) mapActivityPage(ctx context.Context, q mapActivityQuery) (mapActivityPage, error) {
	out := mapActivityPage{Activities: []mapActivity{}}
	if !c.mapActivityAllowed() {
		return out, nil
	}
	p, err := q.storeQuery()
	if err != nil {
		return out, err
	}
	page, err := c.reads.MapTrackingActivities(ctx, p, c.now())
	if err != nil {
		return out, err
	}
	if page.NextID != 0 {
		out.NextCursor = strconv.FormatInt(page.NextTS, 36) + "." + strconv.FormatInt(page.NextID, 36)
	}
	out.Activities = c.resolveMapActivities(ctx, page.Activities)
	if !c.mapActivityAllowed() {
		return mapActivityPage{Activities: []mapActivity{}}, nil
	}
	return out, nil
}

func (c *Core) mapActivitySource(ctx context.Context, q mapActivityQuery) (*mapActivitySource, error) {
	if !c.mapActivityAllowed() {
		return nil, nil
	}
	id, _, ok := strings.Cut(q.ID, ".")
	if !ok || mapActivityInt(id) == 0 {
		return nil, nil
	}
	q.Cursor = ""
	p, err := q.storeQuery()
	if err != nil {
		return nil, err
	}
	p.ID = mapActivityInt(id)
	page, err := c.reads.MapTrackingActivities(ctx, p, c.now())
	if err != nil {
		return nil, err
	}
	for _, activity := range c.resolveMapActivities(ctx, page.Activities) {
		if activity.ID == q.ID && c.mapActivityAllowed() {
			return &mapActivitySource{Source: activity.Source}, nil
		}
	}
	return nil, nil
}

func (c *Core) resolveMapActivities(ctx context.Context, rows []store.MapTrackingActivity) []mapActivity {
	out := make([]mapActivity, 0, len(rows))
	var keys []string
	for _, row := range rows {
		for _, place := range row.Places {
			if place.Address != "" && place.Point == nil {
				keys = append(keys, graph.AddressKey(place.Address))
			}
		}
	}
	cached := c.graph.CachedMapAddresses(ctx, keys)
	for _, row := range rows {
		title, sourceLabel := mapActivityTitle(row)
		activity := mapActivity{Kind: row.Details.Kind, Title: title, Start: row.Start, End: row.End,
			Status: row.Status, Owned: row.Owned, SourceLabel: sourceLabel}
		for _, place := range row.Places {
			if point, ok := resolveMapTrackingPlace(place, row.Details.Kind, cached); ok {
				activity.Points = append(activity.Points, point)
				activity.Source = place.Source
			}
		}
		if len(activity.Points) == 0 {
			continue
		}
		activity.ID = strconv.FormatInt(row.ID, 36) + "." + strconv.FormatInt(activity.Source.ConversationID, 36) +
			"." + strconv.FormatInt(activity.Source.ItemID, 36)
		out = append(out, activity)
	}
	return out
}

func mapActivityTitle(row store.MapTrackingActivity) (title, sourceLabel string) {
	switch row.Details.Kind {
	case trk.KindDelivery:
		return "Package delivery", "Package tracking update"
	case trk.KindFlight:
		return "Flight", "Flight itinerary"
	case trk.KindRide:
		for _, service := range trk.RideServices {
			if strings.EqualFold(service.Name, row.Details.Company) {
				if row.Details.Status == trk.StatusCompleted {
					return service.Name + " ride", service.Name + " receipt"
				}
				return service.Name + " ride", service.Name + " ride confirmation"
			}
		}
		return "Ride", "Ride confirmation"
	default:
		if row.Airbnb {
			return "Airbnb stay", "Airbnb reservation"
		}
		return "Stay", "Stay reservation"
	}
}

func resolveMapTrackingPlace(place store.MapTrackingPlace, kind string, cached map[string][2]float64) (mapActivityPoint, bool) {
	result := mapActivityPoint{Role: place.Role}
	switch place.Role {
	case "origin":
		result.Label = "Origin"
		if kind == trk.KindRide {
			result.Label = "Pickup"
		}
	case "destination":
		result.Label = "Destination"
		if kind == trk.KindRide {
			result.Label = "Drop-off"
		}
	case "current":
		result.Label = "Recorded checkpoint"
	case "stay":
		result.Label = "Stay"
	}

	if airport, ok := trk.AirportMapPoint(place.Airport); ok {
		result.MapCoordinate = airport
		result.Label = strings.ToUpper(place.Airport)
		if name := trk.AirportName(place.Airport); name != "" {
			result.Label = name + " (" + result.Label + ")"
		}
		return result, true
	}
	if place.Point != nil && place.Point.Valid() {
		result.MapCoordinate = *place.Point
		return result, true
	}
	if hit, found := cached[graph.AddressKey(place.Address)]; place.Address != "" && found {
		result.MapCoordinate = trk.MapCoordinate{Lat: hit[0], Lon: hit[1]}
		return result, result.MapCoordinate.Valid()
	}
	return result, false
}
