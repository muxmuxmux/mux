package api

import (
	"encoding/json"
	"testing"

	"most/core/loginbundle"
	"most/core/networks"
	"most/core/sources/gmail"
	"most/core/store"
)

// TestLoginChecklist: rows saved by an earlier version stay listed, follow this device's
// classification, turn done once their network has an account, and leave when dismissed.
func TestLoginChecklist(t *testing.T) {
	c, _ := newBareCore(t)
	saved, _ := json.Marshal([]loginbundle.Other{
		{Network: "telegram", Account: "telegram:1", Label: "Alice", Treatment: loginbundle.Link},
		{Network: "gmessages", Account: "gmessages:1", Label: "Alice", Treatment: loginbundle.Link},
		{Network: gmail.IMAPNetwork, Account: "imap:fixture", Label: "bob@example.com", Treatment: loginbundle.Copy},
	})
	if err := c.Store.SetMeta(c.ctx, loginsChecklistMeta, string(saved)); err != nil {
		t.Fatal(err)
	}
	if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: "telegram:2", Kind: "chat", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	call := func(method string, params any) []LoginItem {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"method": method, "params": params})
		var resp struct {
			OK     bool        `json:"ok"`
			Error  string      `json:"error"`
			Result []LoginItem `json:"result"`
		}
		if err := json.Unmarshal(c.Call(raw), &resp); err != nil || !resp.OK {
			t.Fatalf("%s: %v %s", method, err, resp.Error)
		}
		return resp.Result
	}
	rows := call("logins.checklist", nil)
	want := []LoginItem{
		{Network: "telegram", Account: "telegram:1", Label: "Alice", Treatment: loginbundle.Link, Status: "done"},
		{Network: "gmessages", Account: "gmessages:1", Label: "Alice", Treatment: loginbundle.PhoneOnly, Status: "pending"},
		{Network: gmail.IMAPNetwork, Account: "imap:fixture", Label: "bob@example.com", Treatment: loginbundle.Reauth, Status: "pending"},
	}
	if len(rows) != len(want) {
		t.Fatalf("checklist %+v", rows)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, rows[i], want[i])
		}
	}
	after := call("logins.checklist_dismiss", map[string]string{"network": "gmessages", "account": "gmessages:1"})
	if len(after) != 2 || after[0].Network != "telegram" || after[1].Network != gmail.IMAPNetwork {
		t.Fatalf("after dismissing: %+v", after)
	}
}

// TestSignInFileMethodsAreGone: no method copies this device's sign-ins (data-exports.md).
func TestSignInFileMethodsAreGone(t *testing.T) {
	c, _ := newBareCore(t)
	for _, method := range []string{"logins.export", "logins.preview", "logins.restore"} {
		raw, _ := json.Marshal(map[string]any{"method": method, "params": map[string]string{}})
		var resp Response
		if err := json.Unmarshal(c.Call(raw), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.OK {
			t.Errorf("%s still answers", method)
		}
	}
}

// TestEveryNetworkHasLoginTreatment: every network says how a second device signs in to it.
func TestEveryNetworkHasLoginTreatment(t *testing.T) {
	ids := append(networks.IDs(), gmail.Network, gmail.IMAPNetwork, gmail.POP3Network, "github", "outlook")
	for _, id := range ids {
		if _, known := loginbundle.TreatmentOf(id); !known {
			t.Errorf("network %q has no sign-in treatment in loginbundle", id)
		}
	}
}
