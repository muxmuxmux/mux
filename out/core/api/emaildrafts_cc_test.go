package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"most/core/sources/gmail/gmailtest"
)

// emailDraftsFixture is a core with one Gmail account signed in to a fake Gmail, reached through
// a proxy that can hold a command.
type emailDraftsFixture struct {
	t         *testing.T
	gmail     *gmailtest.IMAP
	proxy     *draftHoldProxy
	core      *Core
	accountID string
}

func newEmailDraftsFixture(t *testing.T) *emailDraftsFixture {
	t.Helper()
	const addr, pass = "alice.test@gmail.com", "abcdefghijklmnop"
	f := &emailDraftsFixture{t: t, gmail: gmailtest.New(t, addr, pass), accountID: "gmail:" + addr}
	f.proxy = newDraftHoldProxy(t, f.gmail.Addr())
	testGmailServers = gmailServers{imap: f.proxy.ln.Addr().String(), smtp: "127.0.0.1:1", plain: true}
	draftTestDelay = 100 * time.Millisecond
	t.Cleanup(func() { testGmailServers = gmailServers{}; draftTestDelay = 0 })
	f.core, _ = newBareCore(t)
	var login LoginStepResponse
	if err := json.Unmarshal(call(t, f.core, "login.start", map[string]any{"network": "gmail", "flow_id": "app_password"}), &login); err != nil {
		t.Fatal(err)
	}
	call(t, f.core, "login.submit", map[string]any{"login_id": login.LoginID, "input": map[string]any{"email": addr, "app_password": pass}})
	f.waitFor("the account to run", func() bool { return f.core.draftAccount(f.accountID) != nil })
	return f
}

func (f *emailDraftsFixture) waitFor(what string, cond func() bool) {
	f.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	f.t.Fatalf("timed out: %s", what)
}

// setDraft saves a new-email draft to bob@example.com through the API.
func (f *emailDraftsFixture) setDraft(id string, cc []string, subject, body string) StandaloneDraft {
	f.t.Helper()
	raw := call(f.t, f.core, "email.draft.set", map[string]any{"id": id, "to": []string{"bob@example.com"}, "cc": cc, "subject": subject, "body": body})
	var d StandaloneDraft
	if err := json.Unmarshal(raw, &d); err != nil || d.ID == "" {
		f.t.Fatalf("draft not saved: %s", raw)
	}
	return d
}

// stored returns the stored new-email draft with a subject, or nil.
func (f *emailDraftsFixture) stored(subject string) *StandaloneDraft {
	f.t.Helper()
	list, err := f.core.standaloneDrafts(f.accountID)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, d := range list {
		if d.Subject == subject {
			return d
		}
	}
	return nil
}

// inGmail returns the drafts in Gmail whose message holds text.
func (f *emailDraftsFixture) inGmail(text string) []gmailtest.Msg {
	var out []gmailtest.Msg
	for _, d := range f.gmail.Drafts() {
		if strings.Contains(string(d.Raw), text) {
			out = append(out, d)
		}
	}
	return out
}

// waitSynced waits until the draft with a subject is in Gmail once, with the text it has here.
func (f *emailDraftsFixture) waitSynced(subject string) *StandaloneDraft {
	f.t.Helper()
	f.waitFor("the draft "+subject+" in Gmail", func() bool {
		d := f.stored(subject)
		return d != nil && d.UID != 0 && d.Hash == textHash(standaloneBody(d)) && len(f.inGmail("Subject: "+subject)) == 1
	})
	return f.stored(subject)
}

// A change of a new-email draft's Cc alone is saved to Gmail like any other change of the draft
// (email.md, Drafts).
func TestStandaloneDraftCcChangeIsSaved(t *testing.T) {
	f := newEmailDraftsFixture(t)
	lunch := f.setDraft("", nil, "Lunch", "At noon")
	f.waitSynced("Lunch")
	f.setDraft(lunch.ID, []string{"carol@example.com"}, "Lunch", "At noon")
	f.waitFor("the Cc in Gmail", func() bool { return len(f.inGmail("carol@example.com")) == 1 })
	f.waitSynced("Lunch")
}

// A draft synced before Cc counted as part of its text keeps that sync: it is not taken for
// edited here, and a change of its Cc alone is still saved (email.md, Drafts).
func TestStandaloneDraftSyncedWithoutCcHash(t *testing.T) {
	f := newEmailDraftsFixture(t)
	// withoutCcHash stores the draft as it was last synced when the hash left Cc out.
	withoutCcHash := func(d *StandaloneDraft) {
		t.Helper()
		d.Hash = textHash(standaloneBodyWithoutCc(d))
		if err := f.core.putStandalone(d); err != nil {
			t.Fatal(err)
		}
	}

	// Deleted in Gmail: it goes here too, instead of being saved to Gmail again as edited.
	f.setDraft("", []string{"carol@example.com"}, "Trip", "Leaving at eight")
	trip := f.waitSynced("Trip")
	withoutCcHash(trip)
	f.gmail.RemoveDraft(trip.UID)
	if err := f.core.importDrafts(f.accountID); err != nil {
		t.Fatal(err)
	}
	if f.stored("Trip") != nil {
		t.Fatal("a draft deleted in Gmail stayed, taken for edited here")
	}

	// Changed in Cc alone: the change reaches Gmail.
	f.setDraft("", []string{"carol@example.com"}, "Picnic", "Bring a blanket")
	picnic := f.waitSynced("Picnic")
	withoutCcHash(picnic)
	f.setDraft(picnic.ID, []string{"dave@example.com"}, "Picnic", "Bring a blanket")
	f.waitFor("the new Cc in Gmail", func() bool {
		return len(f.inGmail("dave@example.com")) == 1 && len(f.inGmail("carol@example.com")) == 0
	})
	f.waitSynced("Picnic")
}
