package graph

import (
	"context"

	"most/core/graph/geo"
)

// photoHome is a person placed on the Map by their photos: inferred, or accepted by the user.
type photoHome struct {
	home     home
	inferred bool
}

// photoHomes places the Google Photos people who have no home of their own at the city their
// photos suggest (marked inferred) or the user accepted (google-photos.md "Where they probably live").
func (g *Graph) photoHomes(ctx context.Context, placed []home, hidden map[string]bool) []photoHome {
	if !g.SourceOn(ctx, SourceGPhotos) {
		return nil
	}
	have := map[int64]bool{}
	for _, h := range placed {
		have[h.person.ID] = true
	}
	rows, err := g.main.QueryContext(ctx, `SELECT DISTINCT pi.person_id FROM most_person_identity pi JOIN most_identity i ON i.id = pi.identity_id
		WHERE i.network = 'gphotos'`)
	if err != nil {
		return nil
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil && !have[id] {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if len(ids) == 0 {
		return nil
	}
	ps, err := g.loadPeople(ctx, ids, nil)
	if err != nil {
		return nil
	}
	var out []photoHome
	for _, id := range ids {
		p := ps.byID[id]
		if p == nil || !p.shown(hidden) {
			continue
		}
		facts, err := g.photoFacts(ctx, p)
		if err != nil {
			continue
		}
		for _, f := range facts {
			if f.Predicate != "photo_home" && f.Predicate != PredLivesIn {
				continue
			}
			pl, ok := geo.City(f.Text, "")
			if !ok {
				continue
			}
			out = append(out, photoHome{home: home{person: p, place: pl, address: f.Text, why: f.Sources}, inferred: f.Predicate == "photo_home"})
			break
		}
	}
	return out
}
