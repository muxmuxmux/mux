package gphotos

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestMapCellsViewport (google-photos.md "Photos on the Map"): photos are counted per cell in SQL,
// only the viewport's cells come back, each with its newest photo as the cover; a phone photo that
// is also a Google Photos photo counts once; the antimeridian and the whole world work; the cache
// follows a new photo; and at the spread zoom a few photos at one point are listed one by one.
func TestMapCellsViewport(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	now := time.Now().UnixMilli()
	add := func(key string, lat, lon float64, ts int64, local string) {
		if _, err := st.DB.Exec(`INSERT INTO most_gphotos_photo (photo_key, title, taken_ts, city, lat1, lon1, local_uri, updated_ts)
			VALUES (?, ?, ?, 'Vienna', ?, ?, ?, ?)`, key, key, ts, lat, lon, local, now); err != nil {
			t.Fatal(err)
		}
	}
	addDevice := func(id, uri string, lat, lon float64, ts int64) {
		if _, err := st.DB.Exec(`INSERT INTO most_device_photo (media_id, uri, taken_ts, city, lat2, lon2, scanned_ts) VALUES (?, ?, ?, 'Vienna', ?, ?, ?)`,
			id, uri, ts, lat, lon, now); err != nil {
			t.Fatal(err)
		}
	}
	// Vienna: three Google Photos photos and two phone photos, one of which is also g2.
	add("g1", 48.2, 16.3, 1000, "")
	add("g2", 48.2, 16.3, 3000, "content://media/2")
	add("g3", 48.2, 16.4, 2000, "")
	addDevice("d1", "content://media/2", 48.21, 16.37, 3000) // the same photo as g2
	addDevice("d2", "content://media/9", 48.21, 16.37, 5000)
	// Fiji, east of the antimeridian, and Samoa, west of it.
	add("f1", -17.7, 178.1, 100, "")
	add("s1", -13.8, -171.8, 100, "")

	world := MapQuery{Zoom: 2, South: -85, West: -180, North: 85, East: 180}
	cells, err := MapCells(ctx, st, world)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, c := range cells {
		total += c.Count
	}
	if total != 6 {
		t.Fatalf("world: %d photos in %+v", total, cells)
	}
	// Vienna is one cell at zoom 2, its cover the newest photo (the phone's d2), newest cell first.
	if v := cells[0]; v.Count != 4 || v.URI != "content://media/9" || v.Taken != 5000 {
		t.Fatalf("vienna cell %+v", v)
	}

	// A viewport over Austria only.
	austria := MapQuery{Zoom: 10, South: 46, West: 9, North: 49.5, East: 17.5}
	cells, _ = MapCells(ctx, st, austria)
	total = 0
	for _, c := range cells {
		total += c.Count
		if c.Lat < 46 || c.Lat > 49.5 {
			t.Errorf("cell outside the viewport: %+v", c)
		}
		if c.Lat < c.Bounds[0] || c.Lat > c.Bounds[2] || c.Lon < c.Bounds[1] || c.Lon > c.Bounds[3] {
			t.Errorf("cell point outside its bounds: %+v", c)
		}
	}
	if total != 4 || len(cells) < 2 {
		t.Fatalf("austria at zoom 10: %+v", cells)
	}
	// A cell's photos, for the sheet: the same photos as its count.
	for _, c := range cells {
		list, n, err := MapPhotosIn(ctx, st, 0, 0, c.Key, 200)
		if err != nil || n != c.Count || len(list) != c.Count {
			t.Errorf("cell %s lists %d (%d), count %d: %v", c.Key, len(list), n, c.Count, err)
		}
	}

	// Across the antimeridian: Fiji and Samoa, nothing from Europe.
	pacific := MapQuery{Zoom: 3, South: -30, West: 170, North: 0, East: -165}
	cells, _ = MapCells(ctx, st, pacific)
	if len(cells) != 2 {
		t.Fatalf("pacific %+v", cells)
	}
	// Nothing outside any photo.
	if cells, _ = MapCells(ctx, st, MapQuery{Zoom: 6, South: 0, West: 0, North: 10, East: 10}); len(cells) != 0 {
		t.Fatalf("empty viewport %+v", cells)
	}

	// A new photo shows on the next request (the cache follows the index).
	addDevice("d3", "content://media/10", -17.71, 178.11, 9000)
	cells, _ = MapCells(ctx, st, pacific)
	total = 0
	for _, c := range cells {
		total += c.Count
	}
	if total != 3 {
		t.Fatalf("new photo not counted: %+v", cells)
	}

	// From the spread zoom, a point with a few photos lists each photo, with its own cover.
	cells, _ = MapCells(ctx, st, MapQuery{Zoom: 16, South: 48.19, West: 16.29, North: 48.22, East: 16.38})
	uris := map[string]bool{}
	for _, c := range cells {
		if c.Count != 1 {
			t.Errorf("spread cell with %d photos: %+v", c.Count, c)
		}
		uris[c.URI] = true
	}
	if len(cells) != 3 || !uris["content://media/9"] || !uris["content://media/2"] {
		t.Fatalf("spread %+v", cells)
	}
}

func TestMapCellPreviewsAreAvailableAndBounded(t *testing.T) {
	st := newStore(t)
	for i := 1; i <= 5; i++ {
		uri := fmt.Sprintf("content://media/%d", i)
		if i == 5 {
			uri = ""
		}
		key := fmt.Sprintf("photo-%d", i)
		if _, err := st.DB.Exec(`INSERT INTO most_gphotos_photo (photo_key, title, taken_ts, lat1, lon1, local_uri, updated_ts)
			VALUES (?, ?, ?, 45.4, -75.7, ?, ?)`, key, key, i, uri, i); err != nil {
			t.Fatal(err)
		}
	}
	q := MapQuery{Zoom: 8, South: 45, North: 46, West: -76, East: -75}
	cells, err := MapCells(context.Background(), st, q)
	if err != nil || len(cells) != 1 {
		t.Fatalf("got %v: %v", cells, err)
	}
	cell := cells[0]
	if cell.Count != 5 || cell.Taken != 5 || cell.URI != "" {
		t.Fatalf("cell count or cover changed: %+v", cell)
	}
	if !slices.Equal(cell.Previews, []string{"content://media/4", "content://media/3", "content://media/2"}) {
		t.Fatalf("unexpected previews: %v", cell.Previews)
	}
}

// TestMapCellDeg: a quarter tile per cell, never finer than the phone photos' precision.
func TestMapCellDeg(t *testing.T) {
	if MapCellDeg(0) != 90 || MapCellDeg(2) != 22.5 {
		t.Errorf("zoom 0 %v, zoom 2 %v", MapCellDeg(0), MapCellDeg(2))
	}
	if MapCellDeg(19) != 0.01 {
		t.Errorf("zoom 19 %v", MapCellDeg(19))
	}
}

// TestSpreadCellsKeepTheirOwnPhotos: several points with a few photos each, at the spread zoom, list
// their own photos, newest first and numbered in that order, with the cell's bounds.
func TestSpreadCellsKeepTheirOwnPhotos(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	for i := 0; i < 5; i++ {
		for k := 0; k <= i*2; k++ {
			if _, err := st.DB.Exec(`INSERT INTO most_device_photo (media_id, uri, taken_ts, city, lat2, lon2, scanned_ts) VALUES (?, ?, ?, 'Vienna', ?, ?, 1)`,
				fmt.Sprintf("d%d-%d", i, k), fmt.Sprintf("content://media/%d/%d", i, k), 1000*k+i, 48.105+float64(i)/10, 16.105); err != nil {
				t.Fatal(err)
			}
		}
	}
	cells, err := MapCells(ctx, st, MapQuery{Zoom: 17, South: 48, West: 16, North: 49, East: 17})
	if err != nil || len(cells) != 1+3+5+7+9 {
		t.Fatalf("%d photos, %v", len(cells), err)
	}
	seen := map[string]bool{}
	for i, c := range cells {
		if i > 0 && c.Taken > cells[i-1].Taken {
			t.Errorf("photo %d is newer than the one before it", i)
		}
		point := c.Taken % 1000
		count, newest := int(2*point+1), 2*point
		var index int64
		if count > 1 {
			key := c.Key[strings.LastIndexByte(c.Key, '/')+1:]
			index, _ = strconv.ParseInt(key, 10, 64)
			if strings.Count(c.Key, "/") != 3 {
				t.Errorf("key %q", c.Key)
			}
		}
		if want := fmt.Sprintf("content://media/%d/%d", point, newest-index); c.URI != want || c.Taken != 1000*(newest-index)+point {
			t.Errorf("%s is %s, want %s", c.Key, c.URI, want)
		}
		if c.Lat < c.Bounds[0] || c.Lat > c.Bounds[2] || c.Lon < c.Bounds[1] || c.Lon > c.Bounds[3] || seen[c.Key] {
			t.Errorf("photo %+v outside its cell, or listed twice", c)
		}
		seen[c.Key] = true
	}
}

// TestMapFollowsMatchedPhotos: once a photo is matched with the phone's own file, the Map counts it
// once and shows it, until the match is gone.
func TestMapFollowsMatchedPhotos(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	importBytes(t, st, "takeout-ml-001.tgz", tgz(t, []entry{{"Takeout/Google Photos/Photos from 2019/IMG_0001.jpg.json", sidecar("IMG_0001.jpg", t2019, vienna, viennaLon)}}))
	const uri = "content://media/1"
	if _, err := DeviceAdd(ctx, st, []DevicePhoto{{ID: "i1", URI: uri, Taken: t2019 * 1000, HasGeo: true, Lat: vienna, Lon: viennaLon}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	world := func() (photos int, uris string) {
		t.Helper()
		cells, err := MapCells(ctx, st, MapQuery{Zoom: 2, South: -85, West: -180, North: 85, East: 180})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cells {
			photos += c.Count
			uris += c.URI
		}
		return photos, uris
	}
	if n, _ := world(); n != 2 {
		t.Fatalf("%d photos before matching", n)
	}
	if n, err := MatchLocal(ctx, st, []LocalImage{{ID: "i1", URI: uri, Name: "IMG_0001.jpg", Taken: t2019 * 1000}}); err != nil || n != 1 {
		t.Fatalf("%d matched, %v", n, err)
	}
	if n, uris := world(); n != 1 || uris != uri {
		t.Fatalf("%d photos (%s) after matching", n, uris)
	}
	if _, err := MatchLocal(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	if n, _ := world(); n != 2 {
		t.Fatalf("%d photos after the match went", n)
	}
}
