package gphotos

import (
	"context"
	"testing"
	"time"

	"most/core/people"
	"most/core/store"
)

// breakPhotoColumn makes reading one column of the photo index fail while its rows are read, as a
// busy or damaged database does: the query itself succeeds.
func breakPhotoColumn(t *testing.T, st *store.Store, column string) {
	t.Helper()
	cols := ""
	for _, c := range []string{"id", "photo_key", "title", "taken_ts", "media_path", "size", "city", "lat1", "lon1", "local_id", "local_uri", "updated_ts"} {
		if c == column {
			c = "json_extract('{' || title, '$') AS " + c
		}
		cols += ", " + c
	}
	for _, q := range []string{`ALTER TABLE most_gphotos_photo RENAME TO photo_rows`,
		`CREATE VIEW most_gphotos_photo AS SELECT ` + cols[2:] + ` FROM photo_rows`} {
		if _, err := st.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
}

// TestFailedReadsAreNotEmptyLists: a list whose rows could not be read is an error, never the part
// of it that was, which would look like a person with no photos.
func TestFailedReadsAreNotEmptyLists(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	importBytes(t, st, "takeout-re-001.tgz", tgz(t, library()))
	if _, err := people.NewEngine(st).Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	var alice int64
	if err := st.DB.QueryRow(`SELECT pi.person_id FROM most_person_identity pi JOIN most_identity i ON i.id = pi.identity_id
		WHERE i.network = 'gphotos' AND i.native_id = 'alice ford'`).Scan(&alice); err != nil {
		t.Fatal(err)
	}
	if _, err := DeviceAdd(ctx, st, []DevicePhoto{{ID: "i1", URI: "content://media/1", Taken: t2019 * 1000, HasGeo: true, Lat: vienna, Lon: viennaLon}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	breakPhotoColumn(t, st, "city")
	if list, _, err := PersonPhotos(ctx, st, alice, 0); err == nil {
		t.Errorf("a person's photos = %+v", list)
	}
	if list, err := Suggestions(ctx, st, alice, 0, time.UTC); err == nil {
		t.Errorf("suggestions = %+v", list)
	}
	if list, err := SuggestionsFor(ctx, st, "content://media/1", time.UTC); err == nil {
		t.Errorf("suggestions for a photo = %+v", list)
	}
}

func TestPairCutReportsAFailedRead(t *testing.T) {
	st := newStore(t)
	importBytes(t, st, "takeout-re-002.tgz", tgz(t, library()))
	if _, err := st.DB.Exec(`UPDATE most_gphotos_photo SET size = 0`); err != nil {
		t.Fatal(err)
	}
	breakPhotoColumn(t, st, "media_path")
	if err := NewWriter(st, nil).PairCut(context.Background()); err == nil {
		t.Error("sizes counted as paired though the photos could not be read")
	}
}
