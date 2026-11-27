package api

import (
	"encoding/json"
	"os"
	"testing"

	"most/core/people"
	"most/core/store"
)

func TestDismissedSuggestionsShowsExistingPeopleAndGroupOperations(t *testing.T) {
	t.Setenv("HOME", os.Getenv("HOME"))
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	c, err := New(Config{DataDir: t.TempDir(), LogLevel: "warn", Networks: []string{"whatsapp"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)
	account := &store.Account{ID: "whatsapp:example", Network: "whatsapp", Kind: "chat"}
	if err = c.Store.UpsertAccount(c.ctx, account); err != nil {
		t.Fatal(err)
	}
	for native, name := range map[string]string{"first": "Alice Example", "second": "Bob Example"} {
		id, _, err := c.Store.EnsureIdentity(c.ctx, "whatsapp", native, "")
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Store.SetIdentityName(c.ctx, id, name); err != nil {
			t.Fatal(err)
		}
	}
	group, _, err := c.Store.EnsureConversation(c.ctx, "!synthetic-group", account.ID, "group")
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []people.Op{
		{ID: "person-reject", TS: 1000, Kind: people.OpDismiss, Args: people.OpArgs{
			A: []people.Ref{{Network: "whatsapp", NativeID: "first"}},
			B: []people.Ref{{Network: "whatsapp", NativeID: "second"}},
		}},
		{ID: "group-reject", TS: 2000, Kind: people.OpGroupDismiss, Args: people.OpArgs{
			Conversations: []string{"!synthetic-group", "!deleted-synthetic-group"},
		}},
		{ID: "rename", TS: 3000, Kind: people.OpRename},
	} {
		raw, _ := json.Marshal(op.Args)
		if _, err = c.Store.DB.Exec(`INSERT INTO most_merge_op(op_id, ts, kind, args) VALUES(?,?,?,?)`,
			op.ID, op.TS, op.Kind, string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	var page dismissedSuggestionsPage
	if err = json.Unmarshal(call(t, c, "people.dismissed_suggestions", map[string]any{"profile_id": "everything"}), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Rows) != 2 || page.NextOffset != 0 {
		t.Fatalf("unexpected history page: %+v", page)
	}
	first, second := page.Rows[0], page.Rows[1]
	if !first.Group || first.At != 2000 || first.Candidates[0].ID != group || first.Candidates[1].ID != 0 {
		t.Fatalf("unexpected group dismissal: %+v", first)
	}
	if second.Group || second.Candidates[0].Name != "Alice Example" || second.Candidates[1].Name != "Bob Example" {
		t.Fatalf("unexpected contact dismissal: %+v", second)
	}
}
