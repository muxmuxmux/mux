package gmail

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap"

	"most/core/sources/gmail/gmailtest"
)

// TestQueuedActionsSurviveARestart (email.md, Actions): actions taken without a connection reach the
// server after mux restarts, together with one taken before the new run connects.
func TestQueuedActionsSurviveARestart(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, "")
	uid := h.f.Add(&gmailtest.Msg{ThrID: 1, Labels: []string{`\Inbox`, "Work things"}, Raw: mkMail("alice@example.com", me, "", "Plans", "q1@example.com", "", "Hi")})
	gone := h.f.Add(&gmailtest.Msg{ThrID: 2, Labels: []string{`\Inbox`}, Raw: mkMail("bob@example.com", me, "", "Lunch", "q2@example.com", "", "Noon?")})
	if err := syncPass(t, h.acc); err != nil {
		t.Fatal(err)
	}
	conv, deleted := h.conv(1).ID, h.conv(2).ID
	for _, action := range []string{ActionStar, ActionUnlabel} {
		if err := h.acc.Action(ctx, conv, 0, action, "Work things"); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.acc.Action(ctx, deleted, 0, ActionDelete, ""); err != nil {
		t.Fatal(err)
	}

	old := h.acc
	h.acc = New(old.opts)
	h.acc.synced = old.synced
	if err := h.acc.Action(ctx, conv, 0, ActionArchive, ""); err != nil {
		t.Fatal(err)
	}
	h.run()
	waitFor(t, "the queue sent", func() bool {
		saved, err := h.st.SourceState(ctx, h.acc.ID(), opsKey)
		return err == nil && saved == ""
	})
	if labels, flags := h.f.LabelsOf(uid), h.f.FlagsOf(uid); len(labels) != 0 || !slices.Contains(flags, imap.FlaggedFlag) {
		t.Fatalf("the server has labels %q, flags %q", labels, flags)
	}
	if !slices.Contains(h.f.Moved(), fmt.Sprintf("%d [Gmail]/Trash", gone)) {
		t.Fatal("the deleted email is still in All Mail")
	}
	if p := storedPayload(t, h.st, h.acc.itemNativeID("q1@example.com", "")); !p.Starred || len(p.Labels) != 0 || !h.conv(1).Archived {
		t.Fatalf("the first sync undid the actions: starred %v, labels %q", p.Starred, p.Labels)
	}
}

// TestRecentRefreshFetchesOnlyWhatCanChange: the 15-minute refresh reads the headers and IDs of a
// message once, and after that only its flags and labels.
func TestRecentRefreshFetchesOnlyWhatCanChange(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	h := newHarness(t, "")
	uid := h.f.Add(&gmailtest.Msg{ThrID: 1, Labels: []string{`\Inbox`}, Raw: mkMail("alice@example.com", me, "", "Plans", "r1@example.com", "", "Hi")})
	if err := syncPass(t, h.acc); err != nil {
		t.Fatal(err)
	}
	c := selectMain(t, ctx, h.acc)
	refresh := func() (headers int) {
		t.Helper()
		before := len(h.f.FetchItems())
		if err := h.acc.refreshRecentFlags(ctx, c, 7, map[int64]bool{}); err != nil {
			t.Fatal(err)
		}
		for _, item := range h.f.FetchItems()[before:] {
			if strings.HasPrefix(item, "BODY") || item == "X-GM-MSGID" {
				headers++
			}
		}
		return headers
	}
	if refresh() == 0 {
		t.Fatal("the first refresh did not read the message")
	}
	h.f.SetFlagsQuietly(uid, imap.SeenFlag, imap.FlaggedFlag)
	h.f.SetLabels(uid, `\Inbox`, "Work")
	if n := refresh(); n != 0 {
		t.Fatalf("the second refresh read %d unchanged fields again", n)
	}
	if p := storedPayload(t, h.st, h.acc.itemNativeID("r1@example.com", "")); !p.Seen || !p.Starred || !slices.Equal(p.Labels, []string{`\Inbox`, "Work"}) {
		t.Fatalf("the second refresh missed the changes: %+v", p)
	}
	h.f.Add(&gmailtest.Msg{ThrID: 2, Labels: []string{`\Inbox`}, Raw: mkMail("bob@example.com", me, "", "Lunch", "r2@example.com", "", "Noon?")})
	if refresh() == 0 {
		t.Fatal("a new message was not read")
	}
}

// TestHalfStoredEmailIsStoredAgain (email.md, Messages that fail to store): an email whose
// participants could not be linked is not kept without them, but stored whole by the retry.
func TestHalfStoredEmailIsStoredAgain(t *testing.T) {
	setRetryBackoff(t, 0)
	h := newHarness(t, "")
	h.f.Add(&gmailtest.Msg{ThrID: 1, Labels: []string{`\Inbox`}, Raw: mkMail("alice@example.com", me, "carol@example.com", "Plans", "p1@example.com", "", "Hi")})
	if _, err := h.st.DB.Exec(`CREATE TRIGGER fail_links BEFORE INSERT ON most_item_identity WHEN NEW.role = 'cc' BEGIN SELECT RAISE(ABORT, 'injected failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := syncPass(t, h.acc); err != nil {
		t.Fatal(err)
	}
	native := h.acc.itemNativeID("p1@example.com", "")
	if storedPayload(t, h.st, native) != nil {
		t.Fatal("the email was kept without its participants")
	}
	if _, err := h.st.DB.Exec(`DROP TRIGGER fail_links`); err != nil {
		t.Fatal(err)
	}
	if err := syncPass(t, h.acc); err != nil {
		t.Fatal(err)
	}
	var links int
	if err := h.st.DB.QueryRow(`SELECT COUNT(*) FROM most_item_identity l JOIN most_item i ON i.id = l.item_id
		JOIN most_identity n ON n.id = l.identity_id WHERE i.native_id = ? AND l.role = 'cc' AND n.native_id = 'carol@example.com'`, native).Scan(&links); err != nil || links != 1 {
		t.Fatalf("the retried email has %d links to its Cc recipient: %v", links, err)
	}
}
