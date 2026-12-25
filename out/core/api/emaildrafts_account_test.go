package api

import (
	"encoding/json"
	"testing"

	"most/core/sources/gmail"
	"most/core/store"
)

// A new-email draft stays in the account that created it, even when it is saved with another
// sender: no copy appears in the other account (email.md, Sending account).
func TestStandaloneDraftStaysInItsAccount(t *testing.T) {
	c, _ := newBareCore(t)
	const personal, work = "gmail:alice@example.com", "gmail:alice@work.example.com"
	for _, id := range []string{personal, work} {
		if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: id, Kind: "email", Network: gmail.Network, LoginID: id[len("gmail:"):]}); err != nil {
			t.Fatal(err)
		}
	}
	set := func(id, account, body string) StandaloneDraft {
		t.Helper()
		var d StandaloneDraft
		if err := json.Unmarshal(call(t, c, "email.draft.set", map[string]any{"id": id, "account_id": account,
			"to": []string{"bob@example.com"}, "subject": "Lunch", "body": body}), &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	lunch := set("", personal, "At noon")
	if got := set(lunch.ID, work, "At one"); got.ID != lunch.ID || got.AccountID != personal {
		t.Fatalf("saved as %s in %s", got.ID, got.AccountID)
	}
	list, err := c.emailDraftsList(nil)
	if err != nil || len(list) != 1 || list[0].AccountID != personal || list[0].Body != "At one" {
		t.Fatalf("%d drafts, want the one in the account that created it: %v", len(list), err)
	}
}
