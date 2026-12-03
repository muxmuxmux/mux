package store

import (
	"context"
	"testing"
)

func rosterStore(t *testing.T) (*Store, context.Context) {
	t.Helper()
	return openTest(t), context.Background()
}

// A roster read records groups, names and members; a later complete read marks who left, a full
// read marks groups the account left, and the history keeps every name.
func TestApplyRosterHistory(t *testing.T) {
	st, ctx := rosterStore(t)
	ids := map[string]int64{}
	for _, n := range []string{"421905000101", "421905000102", "421905000103"} {
		id, _, err := st.EnsureIdentity(ctx, "whatsapp", n, "")
		if err != nil {
			t.Fatal(err)
		}
		ids[n] = id
	}
	a, b, c := ids["421905000101"], ids["421905000102"], ids["421905000103"]
	read := func(now int64, full bool, groups ...RosterGroup) {
		t.Helper()
		if err := st.ApplyRoster(ctx, RosterRead{AccountID: "whatsapp:1", Groups: groups, Full: full, Now: now}); err != nil {
			t.Fatal(err)
		}
	}
	read(1000, true, RosterGroup{NativeID: "g1@g.us", Title: "Climbing", Size: 3, Complete: true, Members: []int64{a, b, c}},
		RosterGroup{NativeID: "g2@g.us", Title: "Choir", Size: 2, Complete: true, Members: []int64{a, b}})
	read(2000, true, RosterGroup{NativeID: "g1@g.us", Title: "Climbing club", Size: 2, Complete: true, Members: []int64{a, b}})
	ms, err := st.RosterMemberships(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 || ms[0].Left != 2000 || ms[0].FirstSeen != 1000 {
		t.Fatalf("left member %+v", ms)
	}
	ms, _ = st.RosterMemberships(ctx, a)
	if len(ms) != 2 {
		t.Fatalf("memberships %+v", ms)
	}
	for _, m := range ms {
		switch m.NativeID {
		case "g1@g.us":
			if m.Left != 0 || m.Title != "Climbing club" || m.LastSeen != 2000 {
				t.Fatalf("current group %+v", m)
			}
		case "g2@g.us":
			if m.Left != 2000 {
				t.Fatalf("left group %+v", m)
			}
		}
	}
	var titles int
	if err = st.DB.QueryRow(`SELECT COUNT(*) FROM most_roster_title`).Scan(&titles); err != nil || titles != 3 {
		t.Fatalf("titles %d %v", titles, err)
	}
	// Seen again: back in the group.
	read(3000, false, RosterGroup{NativeID: "g2@g.us", Title: "Choir", Size: 2, Complete: true, Members: []int64{a, b}})
	ms, _ = st.RosterMemberships(ctx, b)
	for _, m := range ms {
		if m.Left != 0 {
			t.Fatalf("rejoined group still left %+v", m)
		}
	}
}

// v58 adds the roster tables to a v57 store with its data, and repeating its body changes nothing.
func TestRosterUpgradeFromV57(t *testing.T) {
	ctx := context.Background()
	db := openMigrationDB(t)
	s := New(db)
	if err := s.upgradeTo(ctx, 57); err != nil {
		t.Fatal(err)
	}
	id, _, err := s.EnsureIdentity(ctx, "whatsapp", "421905000101", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, rosterSchema); err != nil {
		t.Fatalf("repeat v58 body: %v", err)
	}
	if err = s.ApplyRoster(ctx, RosterRead{AccountID: "whatsapp:1", Now: 1, Groups: []RosterGroup{{NativeID: "g@g.us", Members: []int64{id}}}}); err != nil {
		t.Fatal(err)
	}
	var v, identities int
	if err = db.QueryRowContext(ctx, `SELECT version FROM most_version`).Scan(&v); err != nil || v != 58 {
		t.Fatalf("version %d, %v", v, err)
	}
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM most_identity`).Scan(&identities); err != nil || identities != 1 {
		t.Fatalf("identities %d, %v", identities, err)
	}
}
