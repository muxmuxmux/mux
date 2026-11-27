package api

import (
	"encoding/json"
	"testing"

	"most/core/graph"
	"most/core/store"
)

func TestGraphProfileManualConnectionScope(t *testing.T) {
	c, _ := newBareCore(t)
	alice, _ := netPerson(t, c, "telegram", "Alice Example", "alice", "Hello")
	bob, _ := netPerson(t, c, "telegram", "Bob Example", "bob", "Hello")
	charlie, _ := netPerson(t, c, "whatsapp", "Charlie Example", "charlie", "Hello")
	var work store.Profile
	if err := json.Unmarshal(call(t, c, "profiles.create", map[string]any{"name": "Work"}), &work); err != nil {
		t.Fatal(err)
	}
	call(t, c, "profiles.set_account", map[string]any{"profile_id": work.ID, "account_id": "telegram:1", "member": true})
	if err := c.setGraphConnection(manualConnectionParams{ProfileID: work.ID, PersonID: alice, OtherID: charlie, Label: "Friends"}, false); err == nil {
		t.Fatal("out-of-profile contact was linked")
	}
	call(t, c, "graph.connection.save", map[string]any{"profile_id": work.ID, "person_id": alice, "other_id": bob, "label": "Colleagues"})
	rowsFor := func(person int64, profile string) []graph.Connection {
		t.Helper()
		var rows []graph.Connection
		if err := json.Unmarshal(call(t, c, "graph.connections", map[string]any{
			"profile_id": profile, "person_id": person, "limit": 14,
		}), &rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	rows := rowsFor(bob, work.ID)
	if len(rows) != 1 || rows[0].Person.ID != alice || len(rows[0].Manual) != 1 || len(rows[0].Why) != 1 ||
		rows[0].Manual[0].Label != "Colleagues" || rows[0].Why[0].Source != graph.SourceManualConnection {
		t.Fatal("manual source on the reverse profile graph is missing")
	}
	id := rows[0].Manual[0].ID
	if len(rowsFor(alice, store.EverythingProfile)) != 0 {
		t.Fatal("profile-specific relationship was shown in Everything")
	}
	remove := map[string]any{"profile_id": work.ID, "person_id": bob, "other_id": alice, "id": id}
	call(t, c, "graph.connection.remove", remove)
	if len(rowsFor(alice, work.ID)) != 0 {
		t.Fatal("removed relationship was still visible")
	}
}
