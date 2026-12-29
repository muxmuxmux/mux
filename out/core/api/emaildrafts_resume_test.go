package api

import (
	"strings"
	"testing"

	"most/core/sources/gmail/gmailtest"
)

func (f *emailDraftsFixture) importNow() {
	f.t.Helper()
	if err := f.core.importDrafts(f.accountID); err != nil {
		f.t.Fatal(err)
	}
}

// beforeImport runs set, which writes drafts here and in Gmail, with no import reading only some.
func (f *emailDraftsFixture) beforeImport(set func()) {
	lock := f.core.draftLock(f.accountID)
	lock.Lock()
	defer lock.Unlock()
	set()
}

// addThread stores an email from Bob and returns the key of its thread's reply draft.
func (f *emailDraftsFixture) addThread() string {
	f.t.Helper()
	f.gmail.Add(&gmailtest.Msg{ThrID: 42, Labels: []string{`\Inbox`}, Raw: []byte("From: Bob <bob@example.com>\r\n" +
		"To: alice.test@gmail.com\r\nSubject: Coffee?\r\nMessage-ID: <c1@example.com>\r\n\r\nTomorrow at 10?\r\n")})
	native := f.accountID + "/thread/42"
	f.waitFor("the thread", func() bool {
		id, _, err := f.core.Store.ConversationIDByNativeID(f.core.ctx, native)
		return err == nil && id != 0
	})
	return "conv:" + native
}

// New-email drafts whose save failed, or was cut short by the app closing, are saved by the next
// import (email.md, Drafts).
func TestStandaloneDraftSaveIsMadeAgain(t *testing.T) {
	f := newEmailDraftsFixture(t)
	// Never saved.
	if err := f.core.putStandalone(&StandaloneDraft{ID: "mlunch", AccountID: f.accountID, To: []string{"bob@example.com"},
		Subject: "Lunch", Body: "At noon", UpdatedTS: 1}); err != nil {
		t.Fatal(err)
	}
	f.importNow()
	lunch := f.waitSynced("Lunch")
	// Changed since its save.
	lunch.Body = "At one"
	if err := f.core.putStandalone(lunch); err != nil {
		t.Fatal(err)
	}
	f.importNow()
	f.waitFor("the changed text in Gmail", func() bool { return len(f.inGmail("At one")) == 1 && len(f.inGmail("At noon")) == 0 })
	f.waitSynced("Lunch")

	// Saved, but the answer was lost: Gmail's copy is this draft's, not another one.
	f.beforeImport(func() {
		if err := f.core.putStandalone(&StandaloneDraft{ID: "mtrip", AccountID: f.accountID, To: []string{"bob@example.com"},
			Subject: "Trip", Body: "Leaving at eight", UpdatedTS: 1}); err != nil {
			t.Fatal(err)
		}
		f.gmail.AddDraft(&gmailtest.Msg{Raw: []byte("From: alice.test@gmail.com\r\nTo: bob@example.com\r\nSubject: Trip\r\n" +
			"Message-ID: <trip@example.com>\r\n\r\nLeaving at eight\r\n")})
	})
	f.importNow()
	if trip := f.waitSynced("Trip"); trip.ID != "mtrip" || trip.MessageID != "trip@example.com" {
		t.Fatalf("Gmail's copy was not taken for the saved draft: %+v", trip)
	}
	list, err := f.core.standaloneDrafts(f.accountID)
	if err != nil || len(list) != 2 {
		t.Fatalf("%d drafts, want 2: %v", len(list), err)
	}
}

// The same holds for a reply draft, and for clearing it.
func TestReplyDraftSaveIsMadeAgain(t *testing.T) {
	f := newEmailDraftsFixture(t)
	key := f.addThread()
	if err := f.core.Store.SetDraft(f.core.ctx, key, "Yes, 10 works"); err != nil {
		t.Fatal(err)
	}
	f.importNow()
	f.waitFor("the reply draft in Gmail", func() bool {
		saved := f.inGmail("Yes, 10 works")
		return len(saved) == 1 && strings.Contains(string(saved[0].Raw), "In-Reply-To: <c1@example.com>") &&
			f.core.loadSync(f.accountID, key).UID == saved[0].UID
	})
	if err := f.core.Store.SetDraft(f.core.ctx, key, ""); err != nil {
		t.Fatal(err)
	}
	f.importNow()
	f.waitFor("the cleared draft to leave Gmail", func() bool { return len(f.gmail.Drafts()) == 0 })
}

// A reply typed here before the thread's Gmail draft was first read is kept as a draft of its own
// (email.md, Drafts, Conflicts).
func TestReplyDraftWrittenApartFromGmailIsKept(t *testing.T) {
	f := newEmailDraftsFixture(t)
	key := f.addThread()
	f.beforeImport(func() {
		if err := f.core.Store.SetDraft(f.core.ctx, key, "Typed here"); err != nil {
			t.Fatal(err)
		}
		f.gmail.AddDraft(&gmailtest.Msg{ThrID: 42, Raw: []byte("From: alice.test@gmail.com\r\nTo: bob@example.com\r\n" +
			"Subject: Re: Coffee?\r\nIn-Reply-To: <c1@example.com>\r\nMessage-ID: <d2@example.com>\r\n\r\nTyped in Gmail\r\n")})
	})
	f.importNow()
	if got, err := f.core.Store.Draft(f.core.ctx, key); err != nil || got != "Typed in Gmail" {
		t.Fatalf("the thread's draft is %q, %v", got, err)
	}
	list, err := f.core.standaloneDrafts(f.accountID)
	if err != nil || len(list) != 1 || list[0].Body != "Typed here" {
		t.Fatalf("the text typed here was lost: %d drafts, %v", len(list), err)
	}
}

// A new-email draft edited here whose Gmail copy an import found gone, and Gmail then lists in a
// newer version of the same thread: both texts are kept (email.md, Drafts, Conflicts).
func TestStandaloneDraftEditedApartFromGmailIsKept(t *testing.T) {
	f := newEmailDraftsFixture(t)
	f.beforeImport(func() {
		if err := f.core.putStandalone(&StandaloneDraft{ID: "mpicnic", AccountID: f.accountID, To: []string{"bob@example.com"},
			Subject: "Picnic", Body: "Typed here", ThrID: "77", UpdatedTS: 1}); err != nil {
			t.Fatal(err)
		}
		f.gmail.AddDraft(&gmailtest.Msg{ThrID: 77, Raw: []byte("From: alice.test@gmail.com\r\nTo: bob@example.com\r\n" +
			"Subject: Picnic\r\nMessage-ID: <p2@example.com>\r\n\r\nTyped in Gmail\r\n")})
	})
	f.importNow()
	list, err := f.core.standaloneDrafts(f.accountID)
	if err != nil {
		t.Fatal(err)
	}
	bodies := map[string]bool{}
	for _, d := range list {
		bodies[d.Body] = true
	}
	if len(list) != 2 || !bodies["Typed here"] || !bodies["Typed in Gmail"] {
		t.Fatalf("a version of the draft was lost: %v", bodies)
	}
}
