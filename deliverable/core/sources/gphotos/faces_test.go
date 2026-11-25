package gphotos

import (
	"context"
	"testing"

	"most/core/people"
)

// TestFacesNeeded: a person with no picture is offered their phone photos where they are alone
// first, then group photos; photos already tried are not offered again, a group photo gives at most
// one person a picture, and once a person has a picture they are not offered. The counts say who
// has solo photos, only group photos or none on the phone.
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
	recompute := func() {
		t.Helper()
		if _, err := people.NewEngine(st).Recompute(ctx); err != nil {
			t.Fatal(err)
		}
	}
	recompute()
	jobs, stats, err := FacesNeeded(ctx, st, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Alice is alone in IMG_0003 and with Bob in IMG_0001; Bob is only in group photos; Carol's
	// photo is not on the phone.
	if stats != (FaceStats{NoPicture: 3, Solo: 1, MultiOnly: 1, NoLocal: 1}) {
		t.Errorf("stats %+v", stats)
	}
	byName := map[string]FaceJob{}
	for _, j := range jobs {
		byName[j.NativeID] = j
	}
	alice, bob := byName["alice ford"], byName["bob roe"]
	if len(jobs) != 2 || alice.URI != "content://media/external/images/media/3" || len(alice.Candidates) != 2 ||
		alice.Candidates[0].Tagged != 1 || alice.Candidates[1].Tagged != 2 ||
		len(bob.Candidates) != 1 || bob.Candidates[0].URI != "content://media/external/images/media/1" {
		t.Fatalf("%+v", jobs)
	}
	group := bob.Candidates[0].PhotoID
	// No usable face in Alice's solo photo: it is not offered again.
	if err = FacesTried(ctx, st, "alice ford", []int64{alice.Candidates[0].PhotoID}); err != nil {
		t.Fatal(err)
	}
	// Bob's picture is cut from the group photo, which then gives nobody else one.
	ok, err := SetFace(ctx, st, "bob roe", "mxc://most.local/face", group)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, _ = SetFace(ctx, st, "bob roe", "mxc://most.local/other", 0); ok {
		t.Error("a picture replaced")
	}
	recompute()
	jobs, stats, _ = FacesNeeded(ctx, st, 0)
	if len(jobs) != 0 {
		t.Errorf("offered again: %+v", jobs)
	}
	if stats != (FaceStats{NoPicture: 2, Solo: 1, NoLocal: 1, Exhausted: 1}) {
		t.Errorf("stats after %+v", stats)
	}
}
