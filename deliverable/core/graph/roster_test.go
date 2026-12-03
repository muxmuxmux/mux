package graph

import (
	"strings"
	"testing"
	"time"

	"most/core/store"
)

// Roster groups without a chat link their members; members of a group left long ago are linked with
// the years they were in it together; a group with a chat links through the chat only.
func TestRosterGroupLinks(t *testing.T) {
	f := newFixture(t)
	ids := map[string]int64{}
	idents := map[string]int64{}
	for _, n := range []string{"Ana", "Ben", "Cid", "Dan"} {
		ids[n] = f.person(n, "engaged", "whatsapp/"+n)
		idents[n], _, _ = f.st.EnsureIdentity(f.ctx, "whatsapp", n, "")
	}
	y2019 := time.Date(2019, 3, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	y2022 := time.Date(2022, 6, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	apply := func(now int64, full bool, groups ...store.RosterGroup) {
		t.Helper()
		if err := f.st.ApplyRoster(f.ctx, store.RosterRead{AccountID: "whatsapp:1", Now: now, Full: full, Groups: groups}); err != nil {
			t.Fatal(err)
		}
	}
	apply(y2019, true, store.RosterGroup{NativeID: "g1", Title: "Climbing", Size: 4, Complete: true, Members: []int64{idents["Ana"], idents["Ben"]}},
		store.RosterGroup{NativeID: "g2", Title: "Choir", Size: 4, Complete: true, Members: []int64{idents["Ana"], idents["Cid"]}})
	apply(y2022, true, store.RosterGroup{NativeID: "g1", Title: "Climbing", Size: 4, Complete: true, Members: []int64{idents["Ana"], idents["Ben"]}},
		store.RosterGroup{NativeID: "g2", Title: "Choir", Size: 4, Complete: true, Members: []int64{idents["Ana"], idents["Cid"]}})
	apply(f.now.UnixMilli(), true, store.RosterGroup{NativeID: "g1", Title: "Climbing", Size: 4, Complete: true, Members: []int64{idents["Ana"], idents["Ben"]}})
	f.on()
	if c := mustConn(t, f, ids["Ana"], "Ben"); !strings.Contains(c.Line, "1 group: Climbing") {
		t.Fatalf("Ana–Ben %+v", c)
	}
	if c := mustConn(t, f, ids["Ana"], "Cid"); !strings.Contains(c.Line, "Choir (2019–2022)") {
		t.Fatalf("Ana–Cid %+v", c)
	}
	n, err := f.g.networkOf(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n.me != nil && n.meEdges[ids["Cid"]] != nil {
		t.Fatal("a group the account left links the user")
	}
}
