package graph

import (
	"strings"
	"testing"
)

// The Graph page's filters' facts: networks (no address books), tier, star, city; circles with
// names; everyone by default.
func TestNetworkFilterFacts(t *testing.T) {
	f := newFixture(t)
	alice := f.person("Alice", "engaged", "whatsapp/alice", "telegram/1", "androidcontacts/device/a")
	f.person("Bob", "engaged", "whatsapp/bob")
	f.person("Carol", "card", "whatsapp/carol", "email/carol@example.com")
	f.group("Book club", "whatsapp/alice", "whatsapp/bob", "whatsapp/carol")
	f.on()
	f.ingest(ContactCard{NativeID: "device/a", Addresses: []CardAddress{{City: "Ottawa", Country: "Canada"}}})
	if err := f.g.SetStar(f.ctx, alice, true); err != nil {
		t.Fatal(err)
	}
	res, err := f.g.Network(f.ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Nodes) != 3 || res.Total != 3 {
		t.Fatalf("everyone by default: %d of %d", len(res.Nodes), res.Total)
	}
	by := map[string]NetworkNode{}
	for _, n := range res.Nodes {
		by[n.Person.Name] = n
	}
	a := by["Alice"]
	if strings.Join(a.Networks, ",") != "telegram,whatsapp" || !a.Starred || a.City != "Ottawa" || a.Country != "CA" || a.Tier != "engaged" {
		t.Fatalf("alice %+v", a)
	}
	if c := by["Carol"]; c.Tier != "card" || strings.Join(c.Networks, ",") != "email,whatsapp" {
		t.Fatalf("carol %+v", c)
	}
	if len(res.Circles) != 1 || res.Circles[0].Name != "Book club" || res.Circles[0].Count != 3 {
		t.Fatalf("circles %+v", res.Circles)
	}
}
