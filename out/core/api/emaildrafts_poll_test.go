package api

import (
	"testing"
	"time"

	"most/core/sources/gmail/gmailtest"
	"most/core/wakepolicy"
)

// draftPoll returns the state of the account's draft import.
func (f *emailDraftsFixture) draftPoll() draftPoll {
	f.core.mu.Lock()
	defer f.core.mu.Unlock()
	return f.core.gmail[f.accountID].drafts
}

// setDraftsDue sets when the account's drafts are read next.
func (f *emailDraftsFixture) setDraftsDue(at time.Time) {
	f.core.mu.Lock()
	defer f.core.mu.Unlock()
	f.core.gmail[f.accountID].drafts.next = at
}

// holdImports leaves no import running or due soon, so only the ones a test asks for run.
func (f *emailDraftsFixture) holdImports() {
	f.t.Helper()
	f.setDraftsDue(batteryWallNow().Add(draftImportPeriod))
	f.waitFor("no import running", func() bool { return !f.draftPoll().running })
}

func (f *emailDraftsFixture) addGmailDraft(subject string) {
	f.gmail.AddDraft(&gmailtest.Msg{Raw: []byte("From: alice.test@gmail.com\r\nTo: bob@example.com\r\nSubject: " + subject +
		"\r\nMessage-ID: <" + subject + "@example.com>\r\n\r\nText\r\n")})
}

// importsDraft waits until a draft written in Gmail is here and its import has ended.
func (f *emailDraftsFixture) importsDraft(subject string) {
	f.t.Helper()
	f.waitFor("the draft "+subject+" here", func() bool { return f.stored(subject) != nil && !f.draftPoll().running })
}

// The draft import is a poll (battery.md "Polls"): held while the wake policy holds polls, it runs
// once the device wakes, and is then due again 5 minutes later.
func TestDraftImportFollowsThePollPolicy(t *testing.T) {
	f := newEmailDraftsFixture(t)
	c := f.core
	call(t, c, "app.visible", map[string]bool{"visible": false})
	call(t, c, "device.state", map[string]any{"screen_on": false, "power_save": true, "network": "wifi", "reason": "screen_off"})
	if d := c.wakeDecision(); d.PollMode != wakepolicy.PollOnWake {
		t.Fatalf("poll mode = %s (%s)", d.PollMode, d.PollReason)
	}
	// Let the timer loop finish any pass admitted before polls were held before making a draft due.
	c.wakeReminderLoop()
	f.waitFor("the timer loop to finish its prior pass", func() bool { return len(c.reminderWake) == 0 })
	f.holdImports()
	f.addGmailDraft("Lunch")
	due := batteryWallNow().Add(-time.Second)
	f.setDraftsDue(due)
	c.runDue("timer")
	if p := f.draftPoll(); p.running || !p.next.Equal(due) {
		t.Fatalf("a held import ran: %+v", p)
	}
	if next, err := c.nextLoopDue(); err != nil || next == due.UnixMilli() {
		t.Fatalf("a held import drives the timer loop: %v", err)
	}
	call(t, c, "device.state", map[string]any{"screen_on": false, "power_save": true, "network": "cellular", "reason": "network", "wake": true})
	f.importsDraft("Lunch")
	if left := time.Until(f.draftPoll().next); left > draftImportPeriod || left < draftImportPeriod-time.Minute {
		t.Fatalf("the next import is due in %v, want %v", left, draftImportPeriod)
	}
}

// Opening the app reads the drafts once and makes a deletion again that Gmail did not get, also
// when no import is due (email.md, Drafts).
func TestDraftImportRunsWhenTheAppOpens(t *testing.T) {
	f := newEmailDraftsFixture(t)
	c := f.core
	f.holdImports()
	call(t, c, "app.visible", map[string]bool{"visible": false})
	f.setDraft("", nil, "Dinner", "At eight")
	dinner := f.waitSynced("Dinner")
	c.mu.Lock()
	handle := c.gmail[f.accountID]
	delete(c.gmail, f.accountID) // nothing reaches Gmail
	c.mu.Unlock()
	call(t, c, "email.draft.delete", map[string]any{"id": dinner.ID})
	c.mu.Lock()
	c.gmail[f.accountID] = handle
	c.mu.Unlock()
	f.addGmailDraft("Lunch")

	call(t, c, "app.visible", map[string]bool{"visible": true})
	f.importsDraft("Lunch")
	f.waitFor("the deleted draft to leave Gmail", func() bool { return len(f.inGmail("Subject: Dinner")) == 0 })
	if f.stored("Dinner") != nil {
		t.Fatal("a deleted draft came back")
	}
	// The app already is open: nothing more to read.
	before := f.draftPoll()
	call(t, c, "app.visible", map[string]bool{"visible": true})
	if p := f.draftPoll(); p.running || !p.next.Equal(before.next) {
		t.Fatalf("a repeated report read the drafts again: %+v", p)
	}
}

func TestDraftPollDueAt(t *testing.T) {
	now := batteryWallNow()
	for name, c := range map[string]struct {
		poll draftPoll
		want time.Time
	}{
		"not synced":         {draftPoll{}, time.Time{}},
		"running":            {draftPoll{next: now, running: true}, time.Time{}},
		"later":              {draftPoll{next: now.Add(time.Minute)}, now.Add(time.Minute)},
		"the clock set back": {draftPoll{next: now.Add(time.Hour)}, now},
	} {
		if got := c.poll.dueAt(now); !got.Equal(c.want) {
			t.Errorf("%s: due %v, want %v", name, got, c.want)
		}
	}
}

// An app open that finds an import running is served by it, and by one more if that one fails.
func TestDraftPollEnded(t *testing.T) {
	now := batteryWallNow()
	for name, c := range map[string]struct {
		opened, failed bool
		want           time.Time
	}{
		"done":               {false, false, now.Add(draftImportPeriod)},
		"failed":             {false, true, now.Add(draftImportPeriod)},
		"opened meanwhile":   {true, false, now.Add(draftImportPeriod)},
		"opened, but failed": {true, true, now},
	} {
		p := draftPoll{next: now, running: true, opened: c.opened}
		p.ended(now, c.failed)
		if p != (draftPoll{next: c.want}) {
			t.Errorf("%s: %+v, want due %v", name, p, c.want)
		}
	}
}

// A device wake has the timer loop read its schedules again after held polls may run, not only
// before (battery.md "Polls").
func TestPollWindowWakesTheTimerLoop(t *testing.T) {
	c := &Core{reminderWake: make(chan struct{}, 1)}
	c.openPollWindow()
	select {
	case <-c.reminderWake:
	default:
		t.Fatal("held polls wait for the timer loop's next wake")
	}
}

// Draft copies that Gmail did not show when they were deleted here are deleted by the next import,
// and do not come back (email.md, Drafts).
func TestDraftDeletedBeforeGmailShowsIt(t *testing.T) {
	f := newEmailDraftsFixture(t)
	c := f.core
	f.holdImports()
	key := f.addThread()
	convID, _, err := c.Store.ConversationIDByNativeID(c.ctx, key[len("conv:"):])
	if err != nil {
		t.Fatal(err)
	}
	f.waitFor("the email to reply to", func() bool {
		items, err := c.Store.ConversationItems(c.ctx, convID)
		return err == nil && len(items) > 0
	})
	f.beforeImport(func() {
		if err := c.Store.SetDraft(c.ctx, key, "Yes, 10 works"); err != nil {
			t.Fatal(err)
		}
		if err := c.putStandalone(&StandaloneDraft{ID: "mlunch", AccountID: f.accountID, To: []string{"bob@example.com"},
			Subject: "Lunch", Body: "At noon", UpdatedTS: 1}); err != nil {
			t.Fatal(err)
		}
	})
	f.gmail.BlindSearches(2)
	c.exportThreadDraft(f.accountID, convID, key)
	c.exportStandalone(f.accountID, "mlunch")
	lunch := f.stored("Lunch")
	if st := c.loadSync(f.accountID, key); st.UID != 0 || st.MessageID == "" || lunch.UID != 0 || lunch.MessageID == "" {
		t.Fatalf("the saved copies were found: %+v %+v", st, lunch)
	}

	f.gmail.BlindSearches(2)
	if err := c.Store.SetDraft(c.ctx, key, ""); err != nil {
		t.Fatal(err)
	}
	c.exportThreadDraft(f.accountID, convID, key)
	c.mu.Lock()
	handle := c.gmail[f.accountID]
	delete(c.gmail, f.accountID) // the deletion is made below
	c.mu.Unlock()
	call(t, c, "email.draft.delete", map[string]any{"id": "mlunch"})
	c.mu.Lock()
	c.gmail[f.accountID] = handle
	c.mu.Unlock()
	f.beforeImport(func() { c.deleteGoneDraft(handle.acc, f.accountID, "mlunch") })
	if n := len(f.gmail.Drafts()); n != 2 {
		t.Fatalf("%d copies in Gmail before it shows them, want 2", n)
	}

	f.importNow()
	f.waitFor("the copies to leave Gmail", func() bool { return len(f.gmail.Drafts()) == 0 })
	if text, err := c.getDraft(key); err != nil || text != "" || f.stored("Lunch") != nil {
		t.Fatalf("a deleted draft came back: %q, %v", text, err)
	}
	// Nothing is left to delete: the next import forgets both.
	f.waitFor("no draft work waiting", func() bool { return c.loadSync(f.accountID, key) == (draftSyncState{}) })
	f.importNow()
	if gone, err := c.goneDrafts(f.accountID); err != nil || len(gone) != 0 {
		t.Fatalf("%d deletions still kept, %v", len(gone), err)
	}
}
