package graph

import (
	"strings"
	"testing"
)

// TestSweepLooksEntitiesUpByIndex: a graph.db of the version before gets the indexes when it opens,
// keeps its data, and the sweep of unused entities no longer reads every claim for each entity.
func TestSweepLooksEntitiesUpByIndex(t *testing.T) {
	f := newFixture(t)
	f.person("Alice", "card", "androidcontacts/device/a")
	f.on()
	f.ingest(birthdayCard("a", "1988-11-25"))
	db, err := f.g.conn(true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`DROP INDEX g_claim_object_idx; DROP INDEX g_claim_link_to_idx; UPDATE g_meta SET value = '3' WHERE key = 'version'`); err != nil {
		t.Fatal(err)
	}
	f.g.Close()
	g, err := New(f.dir, f.st.DB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.Close)
	g.Now, g.Location, f.g = f.g.Now, f.g.Location, g
	if n := len(f.cards(KindBirthday)); n != 1 {
		t.Fatalf("%d birthday cards after the upgrade", n)
	}
	if db, err = f.g.conn(true); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(`EXPLAIN QUERY PLAN DELETE FROM g_entity WHERE NOT EXISTS
		(SELECT 1 FROM g_claim c WHERE c.subject = g_entity.id OR c.object = g_entity.id)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err = rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(plan, "; "); !strings.Contains(got, "g_claim_object_idx") || strings.Contains(got, "SCAN c") {
		t.Fatalf("plan %s", got)
	}
}
