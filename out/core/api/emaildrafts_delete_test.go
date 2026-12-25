package api

import (
	"testing"

	"most/core/sources/gmail/gmailtest"
)

// importHeld runs an import that has listed Gmail's drafts and not yet applied them while then
// runs, and waits for its end.
func (f *emailDraftsFixture) importHeld(then func()) {
	f.t.Helper()
	// A listing's connection signs off once the drafts are read.
	f.proxy.holdNext("LOGOUT")
	done := make(chan error, 1)
	go func() { done <- f.core.importDrafts(f.accountID) }()
	f.proxy.waitHeld(f.t)
	then()
	f.proxy.resume()
	if err := <-done; err != nil {
		f.t.Fatal(err)
	}
}

// A new-email draft deleted (as sending does) while an import has already listed its Gmail copy
// does not come back, and the copy is deleted (email.md, Drafts).
func TestStandaloneDraftDeletedDuringImport(t *testing.T) {
	f := newEmailDraftsFixture(t)
	f.setDraft("", nil, "Dinner", "At eight")
	dinner := f.waitSynced("Dinner")
	f.importHeld(func() { call(t, f.core, "email.draft.delete", map[string]any{"id": dinner.ID}) })
	if f.stored("Dinner") != nil {
		t.Fatal("a draft deleted during an import came back")
	}
	f.waitFor("the copy to leave Gmail", func() bool { return len(f.inGmail("Subject: Dinner")) == 0 })
}

// A draft whose Gmail copy could not be deleted with it stays deleted here, and the next import
// deletes the copy (email.md, Drafts).
func TestStandaloneDraftDeletionIsFinishedByImport(t *testing.T) {
	f := newEmailDraftsFixture(t)
	f.setDraft("", nil, "Dinner", "At eight")
	dinner := f.waitSynced("Dinner")
	// Without a running account nothing reaches Gmail.
	c := f.core
	c.mu.Lock()
	handle := c.gmail[f.accountID]
	delete(c.gmail, f.accountID)
	c.mu.Unlock()
	call(t, c, "email.draft.delete", map[string]any{"id": dinner.ID})
	if len(f.inGmail("Subject: Dinner")) != 1 {
		t.Fatal("the copy left Gmail without a running account")
	}
	c.mu.Lock()
	c.gmail[f.accountID] = handle
	c.mu.Unlock()
	if err := c.importDrafts(f.accountID); err != nil {
		t.Fatal(err)
	}
	if f.stored("Dinner") != nil {
		t.Fatal("a deleted draft came back from Gmail")
	}
	if len(f.inGmail("Subject: Dinner")) != 0 {
		t.Fatal("the copy of a deleted draft stayed in Gmail")
	}
}

// An import that ends after its account was removed stores nothing for it.
func TestDraftImportStopsWithItsAccount(t *testing.T) {
	f := newEmailDraftsFixture(t)
	f.gmail.AddDraft(&gmailtest.Msg{Raw: []byte("From: alice.test@gmail.com\r\nTo: bob@example.com\r\n" +
		"Subject: Trip plan\r\nMessage-ID: <trip@example.com>\r\n\r\nDay one\r\n")})
	f.importHeld(func() {
		if err := f.core.removeAccount(f.accountID); err != nil {
			t.Fatal(err)
		}
	})
	if f.stored("Trip plan") != nil {
		t.Fatal("a removed account's draft was stored")
	}
}
