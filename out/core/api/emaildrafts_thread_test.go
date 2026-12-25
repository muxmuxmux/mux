package api

import (
	"testing"

	"most/core/sources/gmail/gmailtest"
	"most/core/store"
)

// Of several reply drafts Gmail holds for one thread, the composer keeps the newest, and an edit
// of it here is not taken for a conflict with the older ones (email.md, Drafts).
func TestReplyDraftFollowsTheNewestOfItsThread(t *testing.T) {
	f := newEmailDraftsFixture(t)
	key := f.addThread()
	addReply := func(messageID, text string) {
		f.gmail.AddDraft(&gmailtest.Msg{ThrID: 42, Raw: []byte("From: alice.test@gmail.com\r\nTo: bob@example.com\r\n" +
			"Subject: Re: Coffee?\r\nIn-Reply-To: <c1@example.com>\r\nMessage-ID: <" + messageID + ">\r\n\r\n" + text + "\r\n")})
	}
	f.beforeImport(func() {
		addReply("r1@example.com", "First answer")
		addReply("r2@example.com", "Second answer")
	})
	f.importNow()
	if got, err := f.core.Store.Draft(f.core.ctx, key); err != nil || got != "Second answer" {
		t.Fatalf("the thread's draft is %q, %v", got, err)
	}
	if err := f.core.Store.SetDraft(f.core.ctx, key, "Second answer, edited"); err != nil {
		t.Fatal(err)
	}
	f.importNow()
	if got, err := f.core.Store.Draft(f.core.ctx, key); err != nil || got != "Second answer, edited" {
		t.Fatalf("an edit made here was replaced by %q, %v", got, err)
	}
	if list, err := f.core.standaloneDrafts(f.accountID); err != nil || len(list) != 0 {
		t.Fatalf("an edit made here became %d separate drafts, %v", len(list), err)
	}
}

// Text typed in the composer after an import read the draft is not replaced by Gmail's version
// (email.md, Drafts, Conflicts).
func TestReplaceDraftKeepsTextTypedSince(t *testing.T) {
	c, _ := newBareCore(t)
	const key = "conv:gmail:alice@example.com/thread/1"
	if err := c.Store.SetDraft(c.ctx, key, "Read by the import"); err != nil {
		t.Fatal(err)
	}
	if err := c.setComposerDraft(key, store.ComposerDraft{Text: "Typed since"}); err != nil {
		t.Fatal(err)
	}
	if replaced, err := c.replaceDraft(key, "Read by the import", "From Gmail"); err != nil || replaced {
		t.Fatalf("replaced = %v, %v", replaced, err)
	}
	if got, err := c.getDraft(key); err != nil || got != "Typed since" {
		t.Fatalf("the draft is %q, %v", got, err)
	}
	if replaced, err := c.replaceDraft(key, "Typed since", "From Gmail"); err != nil || !replaced {
		t.Fatalf("replaced = %v, %v", replaced, err)
	}
	c.flushDrafts()
	if got, err := c.getDraft(key); err != nil || got != "From Gmail" {
		t.Fatalf("the draft is %q, %v", got, err)
	}
}
