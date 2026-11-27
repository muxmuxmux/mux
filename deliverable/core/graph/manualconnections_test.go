package graph

import (
	"errors"
	"testing"
)

func TestManualConnectionsLifecycleAndExactEndpoints(t *testing.T) {
	f := newFixture(t)
	alice := f.person("Alice", "card", "androidcontacts/device/alice", "email/alice@example.com")
	bob := f.person("Bob", "card", "androidcontacts/device/bob")
	charlie := f.person("Charlie", "card", "androidcontacts/device/charlie")
	const profile = "profile-example"
	save := func(a, b, id int64, label string) {
		t.Helper()
		if err := f.g.SetManualConnection(f.ctx, profile, a, b, id, label, false); err != nil {
			t.Fatal(err)
		}
	}
	links := func(profileID string) []ManualEdge {
		t.Helper()
		rows, err := f.g.ManualConnections(f.ctx, profileID)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	save(alice, bob, 0, "Former classmates")
	initial := links(profile)
	if len(initial) != 1 || initial[0].A.ID != alice || initial[0].B.ID != bob || initial[0].Label != "Former classmates" {
		t.Fatal("missing manual connection")
	}
	id := initial[0].ID
	if len(links("other-profile")) != 0 {
		t.Fatal("the local relationship crossed profiles")
	}
	if err := f.g.SetManualConnection(f.ctx, profile, bob, alice, 0, "Duplicate", false); err == nil {
		t.Fatal("reverse duplicate accepted")
	}
	if err := f.g.SetManualConnection(f.ctx, profile, alice, charlie, id, "Invalid edit", false); err == nil {
		t.Fatal("an edit changed the other endpoint")
	}
	save(bob, alice, id, "College friends")
	f.g.Close()
	reopened, err := New(f.dir, f.st.DB)
	if err != nil {
		t.Fatal(err)
	}
	f.g = reopened
	t.Cleanup(reopened.Close)
	if edited := links(profile); len(edited) != 1 || edited[0].ID != id || edited[0].Label != "College friends" {
		t.Fatal("edit or stable connection identity lost after reopening")
	}
	if err = f.g.SetState(f.ctx, StatePaused); err != nil {
		t.Fatal(err)
	}
	if _, err = f.g.ManualConnections(f.ctx, profile); !errors.Is(err, ErrOff) {
		t.Fatal("paused Graph exposed connections")
	}
	f.on()
	if len(links(profile)) != 1 {
		t.Fatal("pausing did not retain the relationship")
	}
	move := func(personID int64) {
		t.Helper()
		if _, err := f.st.DB.Exec(`UPDATE most_person_identity SET person_id = ? WHERE identity_id =
			(SELECT id FROM most_identity WHERE network = 'email' AND native_id = 'alice@example.com')`, personID); err != nil {
			t.Fatal(err)
		}
	}
	move(charlie)
	if len(links(profile)) != 0 {
		t.Fatal("part of a split endpoint silently moved the relationship")
	}
	move(alice)
	if len(links(profile)) != 1 {
		t.Fatal("restored exact endpoint did not recover the relationship")
	}
	if err = f.g.SetManualConnection(f.ctx, profile, bob, alice, id, "", true); err != nil {
		t.Fatal(err)
	}
	if len(links(profile)) != 0 {
		t.Fatal("removed manual relationship still displayed")
	}
}

func TestManualConnectionRefusesHiddenAndSelfEndpoints(t *testing.T) {
	f := newFixture(t)
	alice := f.person("Alice", "card", "androidcontacts/device/alice")
	bob := f.person("Bob", "card", "androidcontacts/device/bob")
	self := f.person("Me", "card", "androidcontacts/device/me")
	if _, err := f.st.DB.Exec("UPDATE most_person SET is_self=1 WHERE id=?", self); err != nil {
		t.Fatal(err)
	}
	if err := f.g.HidePerson(f.ctx, bob); err != nil {
		t.Fatal(err)
	}
	for _, target := range []int64{alice, bob, self} {
		if err := f.g.SetManualConnection(f.ctx, "everything", alice, target, 0, "Friends", false); err == nil {
			t.Fatal("invalid manual destination accepted")
		}
	}
}
