package gphotos

import (
	"context"
	"testing"

	"most/core/people"
)

// TestFacesNeeded: a person with no picture is offered their newest phone photo in which they are
// alone; a photo with several people tagged never is; once they have a picture they are not offered.
func TestFacesNeeded(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	importBytes(t, st, "takeout-fc-001.tgz", tgz(t, library()))
	if _, err := MatchLocal(ctx, st, []LocalImage{
		{ID: "1", URI: "content://media/external/images/media/1", Name: "IMG_0001.jpg", Size: 3000, Taken: t2019 * 1000},
		{ID: "3", URI: "content://media/external/images/media/3", Name: "IMG_0003(1).jpg", Size: 1000, Taken: t2026 * 1000},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := people.NewEngine(st).Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	jobs, err := FacesNeeded(ctx, st, 0, nil)
	// Alice is alone in IMG_0003; Bob and Carol are only in photos with others.
	if err != nil || len(jobs) != 1 || jobs[0].NativeID != "alice ford" || jobs[0].URI != "content://media/external/images/media/3" {
		t.Fatalf("%+v %v", jobs, err)
	}
	// A person the app tried already in this run is left out, so its next batch moves on.
	if skipped, _ := FacesNeeded(ctx, st, 0, map[string]bool{"alice ford": true}); len(skipped) != 0 {
		t.Errorf("a tried person offered again: %+v", skipped)
	}
	ok, err := SetFace(ctx, st, "alice ford", "mxc://most.local/face")
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, _ = SetFace(ctx, st, "alice ford", "mxc://most.local/other"); ok {
		t.Error("a picture replaced")
	}
	if _, err = people.NewEngine(st).Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	if jobs, _ = FacesNeeded(ctx, st, 0, nil); len(jobs) != 0 {
		t.Errorf("offered again: %+v", jobs)
	}
}
