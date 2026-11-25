package gphotos

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"most/core/graph/geo"
	"most/core/store"
)

// The phone's own photos (google-photos.md "The phone's own photos"): MediaStore items indexed with
// their time, folder and place (city and a location rounded to 0.01°, never the precise point), and
// the "may be in this photo" suggestions that link them to people.

// DevicePhoto is one MediaStore item as the app reads it. Lat and Lon come from EXIF and are rounded
// before they are stored.
type DevicePhoto struct {
	ID     string  `json:"id"`
	URI    string  `json:"uri"`
	Taken  int64   `json:"taken"`
	Mime   string  `json:"mime"`
	Folder string  `json:"folder"`
	HasGeo bool    `json:"has_geo"`
	Lat    float64 `json:"lat"`
	Lon    float64 `json:"lon"`
}

// DeviceSync takes the phone's complete list of MediaStore IDs: items gone from the phone leave the
// index, and it answers which IDs are new and need reading.
func DeviceSync(ctx context.Context, st *store.Store, ids []string) (fresh []string, removed int, err error) {
	known := map[string]bool{}
	rows, err := st.DB.QueryContext(ctx, `SELECT media_id FROM most_device_photo`)
	if err != nil {
		return nil, 0, err
	}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, 0, err
		}
		known[id] = true
	}
	rows.Close()
	seen := map[string]bool{}
	for _, id := range ids {
		seen[id] = true
		if !known[id] {
			fresh = append(fresh, id)
		}
	}
	tx, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	for id := range known {
		if !seen[id] {
			if _, err = tx.ExecContext(ctx, `DELETE FROM most_device_photo WHERE media_id = ?`, id); err != nil {
				return nil, 0, err
			}
			removed++
		}
	}
	if fresh == nil {
		fresh = []string{}
	}
	return fresh, removed, tx.Commit()
}

// DeviceAdd indexes read items. The location is rounded to 0.01° and placed in a gazetteer city; the
// precise point is not kept.
func DeviceAdd(ctx context.Context, st *store.Store, photos []DevicePhoto, now time.Time) (int, error) {
	var pl placer
	tx, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	n := 0
	for _, p := range photos {
		if p.ID == "" || p.URI == "" {
			continue
		}
		var lat, lon any
		var city, region, country string
		if p.HasGeo && !(p.Lat == 0 && p.Lon == 0) {
			lat, lon = math.Round(p.Lat*100)/100, math.Round(p.Lon*100)/100
			c := pl.at(p.Lat, p.Lon)
			city, region, country = c.city, c.region, c.country
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO most_device_photo (media_id, uri, taken_ts, mime, folder, city, region, country, lat2, lon2, scanned_ts)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (media_id) DO UPDATE SET uri = excluded.uri, taken_ts = excluded.taken_ts,
			mime = excluded.mime, folder = excluded.folder, city = excluded.city, region = excluded.region, country = excluded.country,
			lat2 = excluded.lat2, lon2 = excluded.lon2, scanned_ts = excluded.scanned_ts`,
			p.ID, p.URI, p.Taken, p.Mime, p.Folder, city, region, country, lat, lon, now.UnixMilli()); err != nil {
			return n, err
		}
		n++
	}
	return n, tx.Commit()
}

// DeviceStats counts the phone's indexed photos and those with a place.
func DeviceStats(ctx context.Context, st *store.Store) (total, withGeo int, err error) {
	err = st.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(lat2 IS NOT NULL), 0) FROM most_device_photo`).Scan(&total, &withGeo)
	return total, withGeo, err
}

// deviceMapPhotos are the phone's photos with a place for the Map that are not also Google Photos
// photos (those show once, with their people): everyone's, or the ones linked to a person.
func deviceMapPhotos(ctx context.Context, st *store.Store, personID int64, since int64, limit int) ([]PersonPhoto, error) {
	where := `d.lat2 IS NOT NULL AND d.taken_ts >= ? AND NOT EXISTS (SELECT 1 FROM most_gphotos_photo g WHERE g.local_uri = d.uri)`
	args := []any{since}
	if personID != 0 {
		where += ` AND d.id IN (SELECT dp.photo_id FROM most_device_photo_person dp JOIN most_identity i ON i.network = dp.network AND i.native_id = dp.native_id
			JOIN most_person_identity pi ON pi.identity_id = i.id WHERE pi.person_id = ? AND dp.state = 'accepted')`
		args = append(args, personID)
	}
	rows, err := st.DB.QueryContext(ctx, `SELECT d.uri, d.taken_ts, d.city, d.lat2, d.lon2 FROM most_device_photo d WHERE `+where+
		` ORDER BY d.taken_ts DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PersonPhoto
	for rows.Next() {
		p := PersonPhoto{People: []PhotoPerson{}}
		if err = rows.Scan(&p.URI, &p.Taken, &p.City, &p.Lat, &p.Lon); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Suggestion is a phone photo a person may be in, and why.
type Suggestion struct {
	Photo    PersonPhoto `json:"photo"`
	PersonID int64       `json:"person_id"`
	Name     string      `json:"name"`
	Reason   string      `json:"reason"`
}

const (
	nearWindowMs = 3 * 3600 * 1000
	nearKm       = 25.0
)

type sighting struct {
	from, to int64
	lat, lon float64 // 0,0 when only the city is known
	city     string
	what     string // "photos" or "calendar"
}

// personSightings are where and when a person is known to have been: their Google Photos photos and
// the phone calendar events they attend that have a place.
func personSightings(ctx context.Context, st *store.Store, personID int64) ([]sighting, error) {
	var out []sighting
	rows, err := st.DB.QueryContext(ctx, `SELECT DISTINCT p.taken_ts, p.lat1, p.lon1, p.city FROM most_gphotos_photo p
		WHERE p.lat1 IS NOT NULL AND p.id IN (`+personPhotosQuery+`)`, personID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var s sighting
		var ts int64
		if err = rows.Scan(&ts, &s.lat, &s.lon, &s.city); err != nil {
			rows.Close()
			return nil, err
		}
		s.from, s.to, s.what = ts-nearWindowMs, ts+nearWindowMs, "photos"
		out = append(out, s)
	}
	rows.Close()
	erows, err := st.DB.QueryContext(ctx, `SELECT DISTINCT it.payload FROM most_item it JOIN most_item_identity ii ON ii.item_id = it.id
		JOIN most_person_identity pi ON pi.identity_id = ii.identity_id
		WHERE it.kind = 'event' AND ii.role IN ('host', 'attendee') AND pi.person_id = ?`, personID)
	if err != nil {
		return nil, err
	}
	defer erows.Close()
	for erows.Next() {
		var payload string
		if err = erows.Scan(&payload); err != nil {
			return nil, err
		}
		var e struct {
			Start    int64  `json:"start"`
			End      int64  `json:"end"`
			Location string `json:"location"`
		}
		if json.Unmarshal([]byte(payload), &e) != nil || e.Location == "" || e.Start == 0 {
			continue
		}
		place, ok := geo.Locate(e.Location)
		if !ok {
			continue
		}
		end := max(e.End, e.Start)
		out = append(out, sighting{from: e.Start - 3600*1000, to: end + 3600*1000, city: place.Name, what: "calendar"})
	}
	return out, erows.Err()
}

// Suggestions lists phone photos taken where and when a person was, newest first, leaving out the
// ones already decided for them and the ones that are Google Photos photos of them.
func Suggestions(ctx context.Context, st *store.Store, personID int64, limit int, loc *time.Location) ([]Suggestion, error) {
	return suggest(ctx, st, personID, limit, loc, "")
}

// suggest is Suggestions, for every phone photo or only the one at uri.
func suggest(ctx context.Context, st *store.Store, personID int64, limit int, loc *time.Location, uri string) ([]Suggestion, error) {
	if limit <= 0 {
		limit = 30
	}
	var name string
	if err := st.DB.QueryRowContext(ctx, `SELECT display_name FROM most_person WHERE id = ?`, personID).Scan(&name); err != nil {
		if err == sql.ErrNoRows {
			return []Suggestion{}, nil
		}
		return nil, err
	}
	sights, err := personSightings(ctx, st, personID)
	if err != nil || len(sights) == 0 {
		return []Suggestion{}, err
	}
	rows, err := st.DB.QueryContext(ctx, `SELECT d.id, d.uri, d.taken_ts, d.city, COALESCE(d.lat2, 0), COALESCE(d.lon2, 0) FROM most_device_photo d
		WHERE d.lat2 IS NOT NULL AND (? = '' OR d.uri = ?)
		AND NOT EXISTS (SELECT 1 FROM most_device_photo_person dp JOIN most_identity i ON i.network = dp.network AND i.native_id = dp.native_id
			JOIN most_person_identity pi ON pi.identity_id = i.id WHERE dp.photo_id = d.id AND pi.person_id = ?)
		AND NOT EXISTS (SELECT 1 FROM most_gphotos_photo g WHERE g.local_uri = d.uri AND g.id IN (`+personPhotosQuery+`))
		ORDER BY d.taken_ts DESC`, uri, uri, personID, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Suggestion{}
	first := strings.SplitN(name, " ", 2)[0]
	for rows.Next() {
		var id int64
		p := PersonPhoto{People: []PhotoPerson{}}
		if err = rows.Scan(&id, &p.URI, &p.Taken, &p.City, &p.Lat, &p.Lon); err != nil {
			return nil, err
		}
		for _, s := range sights {
			if p.Taken < s.from || p.Taken > s.to {
				continue
			}
			near := false
			if s.what == "photos" {
				near = geo.Distance(p.Lat, p.Lon, s.lat, s.lon) <= nearKm
			} else {
				near = s.city != "" && s.city == p.City
			}
			if !near {
				continue
			}
			place := p.City
			if place == "" {
				place = s.city
			}
			day := time.UnixMilli(p.Taken).In(loc).Format("2 Jan")
			reason := fmt.Sprintf("%s may be in this photo · you were both in %s on %s", first, place, day)
			if s.what == "calendar" {
				reason = fmt.Sprintf("%s may be in this photo · you were both at an event in %s on %s", first, place, day)
			}
			out = append(out, Suggestion{Photo: p, PersonID: personID, Name: name, Reason: reason})
			break
		}
		if len(out) >= limit {
			break
		}
	}
	return out, rows.Err()
}

// SuggestionsFor lists the people who may be in one phone photo, for the viewer.
func SuggestionsFor(ctx context.Context, st *store.Store, uri string, loc *time.Location) ([]Suggestion, error) {
	// Candidates: people with a Google Photos name or a calendar event; checked one by one.
	rows, err := st.DB.QueryContext(ctx, `SELECT DISTINCT pi.person_id FROM most_person_identity pi JOIN most_identity i ON i.id = pi.identity_id
		WHERE i.network = 'gphotos'
		UNION SELECT DISTINCT pi.person_id FROM most_item it JOIN most_item_identity ii ON ii.item_id = it.id
		JOIN most_person_identity pi ON pi.identity_id = ii.identity_id JOIN most_device_photo d ON d.uri = ?
		WHERE it.kind = 'event' AND ii.role IN ('host', 'attendee') AND it.ts BETWEEN d.taken_ts - 86400000 AND d.taken_ts + 86400000`, uri)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	out := []Suggestion{}
	for _, id := range ids {
		list, err := suggest(ctx, st, id, 1, loc, uri)
		if err != nil {
			return nil, err
		}
		for _, s := range list {
			if s.Photo.URI == uri {
				out = append(out, s)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Decide records Accept (the photo is the person's) or Not right for a phone photo and a person,
// by one of the person's identities, so it follows merges.
func Decide(ctx context.Context, st *store.Store, uri string, personID int64, accept bool, now time.Time) error {
	var photoID int64
	if err := st.DB.QueryRowContext(ctx, `SELECT id FROM most_device_photo WHERE uri = ?`, uri).Scan(&photoID); err != nil {
		return fmt.Errorf("no such phone photo: %w", err)
	}
	var network, native string
	// The Google Photos identity when the person has one, else their first identity.
	if err := st.DB.QueryRowContext(ctx, `SELECT i.network, i.native_id FROM most_identity i JOIN most_person_identity pi ON pi.identity_id = i.id
		WHERE pi.person_id = ? ORDER BY i.network <> 'gphotos', i.id LIMIT 1`, personID).Scan(&network, &native); err != nil {
		return err
	}
	state := "dismissed"
	if accept {
		state = "accepted"
	}
	_, err := st.DB.ExecContext(ctx, `INSERT INTO most_device_photo_person (photo_id, network, native_id, state, decided_ts) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (photo_id, network, native_id) DO UPDATE SET state = excluded.state, decided_ts = excluded.decided_ts`,
		photoID, network, native, state, now.UnixMilli())
	return err
}
