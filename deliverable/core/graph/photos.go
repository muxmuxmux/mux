package graph

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"most/core/graph/geo"
)

// Google Photos (graph.md "From Google Photos", google-photos.md): links between people tagged in
// the same photo, and per person the photos' dates and places. All of it is read from the photo
// index in the main store when asked for; nothing is copied into graph.db.

// SourceGPhotos is the Google Photos source.
const SourceGPhotos = "gphotos"

// EdgePhoto links two people tagged in the same photo.
const EdgePhoto = "photo"

const (
	// maxPhotoPeople is the most people tagged in a photo for it to link them.
	maxPhotoPeople = 20
	maxPhotoPlaces = 5
)

func init() {
	Sources = append(Sources, Source{ID: SourceGPhotos, Name: "Google Photos", Group: "Photos",
		Reads: "The photo index of the Google Photos exports you imported: when each photo was taken, its city and the names you gave the people in it. Never the photos themselves.",
		Gives: "Links between people photographed together, places together, known since and last seen together.",
		Class: "green", Handling: "ingest", Hosts: []string{}, Needs: "A Google Photos export imported", DefaultOn: true})
}

// MainChanged tells Graph that the main store's data it reads changed (an import of Google Photos),
// so its cached edges and moments are recomputed.
func (g *Graph) MainChanged() { g.gen.Add(1) }

// photoTags reads (photo, taken, city, person) rows ordered by photo.
const photoTagsQuery = `SELECT t.photo_id, p.taken_ts, p.city, pi.person_id FROM most_gphotos_tag t
	JOIN most_gphotos_photo p ON p.id = t.photo_id
	JOIN most_identity i ON i.network = 'gphotos' AND i.native_id = t.name_key
	JOIN most_person_identity pi ON pi.identity_id = i.id
	ORDER BY t.photo_id`

// linkPhotos adds a photo link between every two people tagged in the same photo.
func (g *Graph) linkPhotos(ctx context.Context, n *network, link func(x, y int64, kind string, w, max float64, ev string)) error {
	if !g.SourceOn(ctx, SourceGPhotos) {
		return nil
	}
	rows, err := g.main.QueryContext(ctx, photoTagsQuery)
	if err != nil {
		return err
	}
	defer rows.Close()
	var cur int64 = -1
	var taken int64
	var city string
	var members []int64
	flush := func() {
		if len(members) < 2 || len(members) > maxPhotoPeople {
			return
		}
		for i := range members {
			for j := i + 1; j < len(members); j++ {
				link(members[i], members[j], EdgePhoto, 0.25, 3, city)
				if e := n.edges[pairOf(members[i], members[j])]; e != nil {
					if k := e.kinds[EdgePhoto]; k != nil && taken > k.Last {
						k.Last = taken
					}
				}
			}
		}
	}
	seen := map[int64]bool{}
	for rows.Next() {
		var id, ts, pid int64
		var c string
		if err = rows.Scan(&id, &ts, &c, &pid); err != nil {
			return err
		}
		if id != cur {
			flush()
			cur, taken, city, members, seen = id, ts, c, nil, map[int64]bool{}
		}
		if !seen[pid] {
			seen[pid] = true
			members = append(members, pid)
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	flush()
	return nil
}

// monthYear is "Aug 2026".
func monthYear(ms int64, loc *time.Location) string {
	return time.UnixMilli(ms).In(loc).Format("Jan 2006")
}

// photoFacts are a person's facts from the photo index: known since, how many photos and the
// newest, and the places together (graph.md "From Google Photos").
func (g *Graph) photoFacts(ctx context.Context, p *Person) ([]Fact, error) {
	var keys []any
	for _, a := range p.anchors {
		if k, ok := strings.CutPrefix(a, SourceGPhotos+"/"); ok {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 || !g.SourceOn(ctx, SourceGPhotos) {
		return nil, nil
	}
	rows, err := g.main.QueryContext(ctx, `SELECT DISTINCT p.id, p.taken_ts, p.city FROM most_gphotos_photo p
		JOIN most_gphotos_tag t ON t.photo_id = p.id WHERE t.name_key IN (`+strings.TrimSuffix(strings.Repeat("?,", len(keys)), ",")+`)
		ORDER BY p.taken_ts`, keys...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type cityStat struct {
		name        string
		count       int
		first, last int64
	}
	var count int
	var first, last int64
	byCity := map[string]*cityStat{}
	for rows.Next() {
		var id, ts int64
		var city string
		if err = rows.Scan(&id, &ts, &city); err != nil {
			return nil, err
		}
		count++
		if first == 0 || ts < first {
			first = ts
		}
		last = max(last, ts)
		if city == "" {
			continue
		}
		c := byCity[city]
		if c == nil {
			c = &cityStat{name: city, first: ts}
			byCity[city] = c
		}
		c.count++
		c.first = min(c.first, ts)
		c.last = max(c.last, ts)
	}
	if err = rows.Err(); err != nil || count == 0 {
		return nil, err
	}
	loc := g.loc()
	ev := []Evidence{{Source: SourceGPhotos, Label: "Your Google Photos export"}}
	photos := "1 photo"
	if count > 1 {
		photos = fmt.Sprintf("%d photos", count)
	}
	out := []Fact{
		{Predicate: "known_since", Label: "Known since", Text: monthYear(first, loc) + " (photos)", Sources: ev},
		{Predicate: "photos", Label: "In your photos", Text: photos + " · last " + monthYear(last, loc), Sources: ev},
	}
	var cities []*cityStat
	firstCity := ""
	var firstTS int64
	for _, c := range byCity {
		cities = append(cities, c)
		if firstCity == "" || c.first < firstTS || (c.first == firstTS && c.name < firstCity) {
			firstCity, firstTS = c.name, c.first
		}
	}
	sort.Slice(cities, func(i, j int) bool {
		if cities[i].count != cities[j].count {
			return cities[i].count > cities[j].count
		}
		return cities[i].name < cities[j].name
	})
	home := map[string]bool{}
	if g.SourceOn(ctx, SourceContacts) {
		if claims, err := g.activeClaims(ctx, []string{PredLivesAt}, p.anchors); err == nil {
			for _, c := range claims {
				if city := c.str("city"); city != "" {
					home[geo.Fold(city)] = true
				}
			}
		}
	}
	for i, c := range cities {
		if i >= maxPhotoPlaces {
			break
		}
		n := "1 photo"
		if c.count > 1 {
			n = fmt.Sprintf("%d photos", c.count)
		}
		text := c.name + " · " + n + " · " + monthYear(c.last, loc)
		if c.name == firstCity && len(cities) > 1 {
			text += " · first"
		}
		if home[geo.Fold(c.name)] {
			text += " · also where they live"
		}
		out = append(out, Fact{Predicate: "photo_place", Label: "Places together", Text: text, Sources: ev})
	}
	return out, nil
}
