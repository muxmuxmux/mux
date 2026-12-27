package gphotos

import (
	"context"
	"fmt"
	"testing"
	"time"

	"most/core/people"
)

// TestPersonPhotos: a person's photos newest first, with the phone's URI when matched and only the
// date and city when not; and the photos two people share.
func TestPersonPhotos(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	importBytes(t, st, "takeout-pp-001.tgz", tgz(t, library()))
	if _, err := MatchLocal(ctx, st, []LocalImage{{ID: "1", URI: "content://media/1", Name: "IMG_0001.jpg", Size: 3000, Taken: t2019 * 1000}}); err != nil {
		t.Fatal(err)
	}
	if _, err := people.NewEngine(st).Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	person := func(key string) int64 {
		var id int64
		_ = st.DB.QueryRow(`SELECT pi.person_id FROM most_person_identity pi JOIN most_identity i ON i.id = pi.identity_id
			WHERE i.network = 'gphotos' AND i.native_id = ?`, key).Scan(&id)
		return id
	}
	alice, bob := person("alice ford"), person("bob roe")
	list, total, err := PersonPhotos(ctx, st, alice, 2)
	if err != nil || total != 3 || len(list) != 2 || list[0].City != "Lisbon" || list[0].URI != "" {
		t.Fatalf("alice: %+v %d %v", list, total, err)
	}
	shared, total, err := SharedPhotos(ctx, st, alice, bob, 0)
	if err != nil || total != 2 || len(shared) != 2 || shared[1].URI != "content://media/1" || shared[0].Taken <= shared[1].Taken {
		t.Errorf("shared: %+v %d %v", shared, total, err)
	}
	// One place's photos, and the Map's: only photos with a place, coarse points, one person's or all.
	if list, total, _ = PersonPhotos(ctx, st, alice, 0, "Lisbon"); total != 1 || list[0].City != "Lisbon" {
		t.Errorf("lisbon %+v", list)
	}
	all, total, err := MapPhotos(ctx, st, 0, 0, 0)
	if err != nil || total != 3 || all[0].Lat != 38.7 || all[0].Lon != -9.1 {
		t.Errorf("map %+v %d %v", all, total, err)
	}
	if _, total, _ = MapPhotos(ctx, st, bob, 0, 0); total != 2 {
		t.Errorf("bob's map photos %d", total)
	}
	if _, total, _ = MapPhotos(ctx, st, 0, t2026*1000, 0); total != 1 {
		t.Errorf("since 2026: %d", total)
	}
	// Everyone tagged, as persons, for the viewer.
	if len(shared[1].People) != 2 || shared[1].People[0].Name != "Alice Ford" || shared[1].People[1].Name != "Bob Roe" {
		t.Errorf("people %+v", shared[1].People)
	}
}

// TestPhonePhotosAreAllCounted: the total beside a shortened list counts the phone's photos past
// the limit too, on a person's page and in a map group.
func TestPhonePhotosAreAllCounted(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	importBytes(t, st, "takeout-pc-001.tgz", tgz(t, library()))
	if _, err := people.NewEngine(st).Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	var alice int64
	if err := st.DB.QueryRow(`SELECT pi.person_id FROM most_person_identity pi JOIN most_identity i ON i.id = pi.identity_id
		WHERE i.network = 'gphotos' AND i.native_id = 'alice ford'`).Scan(&alice); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i := int64(0); i < 5; i++ {
		id := fmt.Sprintf("i%d", i)
		if _, err := DeviceAdd(ctx, st, []DevicePhoto{{ID: id, URI: "content://media/" + id, Taken: (t2019 + i) * 1000, HasGeo: true, Lat: vienna, Lon: viennaLon}}, now); err != nil {
			t.Fatal(err)
		}
		if err := Decide(ctx, st, "content://media/"+id, alice, true, now); err != nil {
			t.Fatal(err)
		}
	}
	if list, total, err := PersonPhotos(ctx, st, alice, 2); err != nil || len(list) != 2 || total != 8 {
		t.Errorf("%d of %d photos, want 2 of 8, %v", len(list), total, err)
	}
	// One of them turns out to be IMG_0001, which Alice is tagged in: still one photo.
	if n, err := MatchLocal(ctx, st, []LocalImage{{ID: "i0", URI: "content://media/i0", Name: "IMG_0001.jpg", Taken: t2019 * 1000}}); err != nil || n != 1 {
		t.Fatalf("%d matched, %v", n, err)
	}
	list, total, err := PersonPhotos(ctx, st, alice, 0)
	same := 0
	for _, p := range list {
		if p.URI == "content://media/i0" {
			same++
		}
	}
	if err != nil || total != 7 || len(list) != 7 || same != 1 {
		t.Errorf("%d of %d photos, one of them %d times, %v", len(list), total, same, err)
	}
	cells, err := MapCells(ctx, st, MapQuery{Zoom: 2, South: 30, West: 0, North: 60, East: 30})
	if err != nil || len(cells) != 1 || cells[0].Count != 6 {
		t.Fatalf("cells %+v, %v", cells, err)
	}
	if list, total, err := MapPhotosIn(ctx, st, 0, 0, cells[0].Key, 2); err != nil || len(list) != 2 || total != 6 {
		t.Errorf("map group: %d of %d photos, want 2 of 6, %v", len(list), total, err)
	}
}
