package people

import (
	"testing"

	"most/core/store"
)

func TestFacebookExactNameKeys(t *testing.T) {
	person := func(network, name string) identRow {
		return identRow{member: member{Ref: Ref{Network: network}}, Name: name, relation: 2}
	}
	idents := []identRow{
		person(store.FacebookExportNetwork, "Alice Example"),
		person("messenger", "Alice Example"),
		person("whatsapp", "Alice Example"),
		person(store.FacebookExportNetwork, "Bob Example"),
		person(store.FacebookExportNetwork, "Bob Example"),
		person("messenger", "Bob Example"),
		person(store.FacebookExportNetwork, "Carol Example"),
		person("messenger", "Carol Example"),
		person("messenger", "Carol Example"),
		person(store.FacebookExportNetwork, "Eve Example"),
		person("messenger", "eve example"),
	}
	addNameKeys(idents)
	addFacebookNameKeys(idents)

	if len(idents[0].Keys) != 1 || len(idents[1].Keys) != 1 || idents[0].Keys[0] != idents[1].Keys[0] {
		t.Fatal("the unique exact Facebook and Messenger pair did not link")
	}
	for i, id := range idents[2:] {
		if len(id.Keys) != 0 {
			t.Errorf("unexpected name key at index %d", i+2)
		}
	}
}
