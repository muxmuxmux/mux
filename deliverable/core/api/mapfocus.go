package api

import (
	"strconv"
	"strings"

	"most/core/graph"
	"most/core/sources/gphotos"
)

type mapFocusResult struct {
	PersonID int64                  `json:"person_id"`
	Name     string                 `json:"name"`
	Avatar   string                 `json:"avatar,omitempty"`
	Places   []graph.PersonMapPlace `json:"places"`
	gphotos.FocusPhotos
}

func (c *Core) personMapFocus(personID int64, photoLimit int) (*mapFocusResult, error) {
	person, places, err := c.graph.FocusMapPerson(c.ctx, personID)
	if err != nil {
		return nil, err
	}
	out := &mapFocusResult{PersonID: personID, Places: places, FocusPhotos: gphotos.FocusPhotos{Photos: []gphotos.FocusPhoto{}}}
	if person == nil {
		return out, nil
	}
	out.Name, out.Avatar = person.Name, person.Avatar
	if photoLimit <= 0 {
		photoLimit = 24
	}
	photos, err := gphotos.MapFocusPhotos(c.ctx, c.Store, person.ID, min(80, photoLimit))
	if err != nil {
		return nil, err
	}
	out.FocusPhotos = *photos
	return out, nil
}

// mapPlacePhotos resolves the place again so stale or foreign place IDs cannot return media.
func (c *Core) mapPlacePhotos(personID int64, placeID string) ([]gphotos.PersonPhoto, error) {
	empty := []gphotos.PersonPhoto{}
	if placeID == "" {
		return empty, nil
	}
	_, places, err := c.graph.FocusMapPerson(c.ctx, personID)
	if err != nil {
		return nil, err
	}
	for _, place := range places {
		if place.ID == placeID && !place.RedundantMarker && place.PhotoCity != "" {
			return gphotos.PlaceEvidencePhotos(c.ctx, c.Store, personID, place.PhotoCity)
		}
	}
	return empty, nil
}

type mapPersonMatch struct {
	PersonID int64   `json:"person_id"`
	Name     string  `json:"name"`
	Avatar   string  `json:"avatar,omitempty"`
	Place    string  `json:"place,omitempty"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Photo    bool    `json:"photo,omitempty"`
}

func (c *Core) searchMapPeople(query string, limit int) ([]mapPersonMatch, error) {
	out := []mapPersonMatch{}
	if strings.TrimSpace(query) == "" || c.graph.State() != graph.StateOn {
		return out, nil
	}
	if limit <= 0 {
		limit = 12
	}
	limit = min(30, limit)
	matches, err := c.people.Search(c.ctx, query, max(80, limit*8))
	if err != nil || len(matches) == 0 {
		return out, err
	}
	ids := make([]int64, 0, len(matches))
	for _, p := range matches {
		ids = append(ids, p.ID)
	}
	eligible, err := c.graph.FocusMapPeople(c.ctx, ids)
	if err != nil || len(eligible) == 0 {
		return out, err
	}
	homes, err := c.graph.MapPeople(c.ctx)
	if err != nil {
		return nil, err
	}
	var needPhoto []int64
	for id := range eligible {
		if _, ok := homes[strconv.FormatInt(id, 10)]; !ok {
			needPhoto = append(needPhoto, id)
		}
	}
	photoPoints, err := gphotos.PeopleMapPhotoPoints(c.ctx, c.Store, needPhoto)
	if err != nil {
		return nil, err
	}
	for _, m := range matches {
		p := eligible[m.ID]
		if p == nil {
			continue
		}
		hit := mapPersonMatch{PersonID: p.ID, Name: p.Name, Avatar: p.Avatar}
		if home, ok := homes[strconv.FormatInt(p.ID, 10)]; ok {
			hit.Place, hit.Lat, hit.Lon = home.City, home.Lat, home.Lon
		} else if point, ok := photoPoints[p.ID]; ok {
			hit.Lat, hit.Lon, hit.Photo = point.Lat, point.Lon, true
		} else {
			continue
		}
		out = append(out, hit)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}
