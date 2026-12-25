package gmail

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"

	"most/core/sources/gmail/gmailtest"
	"most/core/store"
)

func TestSeqSetsStayWithinTheCommandLimit(t *testing.T) {
	if sets := seqSets(nil); len(sets) != 0 {
		t.Fatalf("no numbers gave %v", sets)
	}
	if sets := seqSets([]uint32{9, 3, 4, 5, 3, 1}); len(sets) != 1 || sets[0].String() != "1,3:5,9" {
		t.Fatalf("sets %v", sets)
	}
	var nums []uint32
	for i := range uint32(5000) {
		nums = append(nums, 4_000_000_000-3*i)
	}
	sets := seqSets(nums)
	found := 0
	for _, set := range sets {
		if n := len(set.String()); n > maxSetLength {
			t.Fatalf("a set of %d characters", n)
		}
		for _, n := range nums {
			if set.Contains(n) {
				found++
			}
		}
	}
	if len(sets) < 2 || found != len(nums) {
		t.Fatalf("%d sets hold %d of %d numbers", len(sets), found, len(nums))
	}
}

// countPayloadWrites counts the item payloads written from now on.
func countPayloadWrites(t *testing.T, st *store.Store) func() int {
	t.Helper()
	for _, q := range []string{
		`CREATE TABLE payload_write (item INTEGER)`,
		`CREATE TRIGGER payload_write_log AFTER UPDATE OF payload ON most_item BEGIN INSERT INTO payload_write VALUES (NEW.id); END`,
	} {
		if _, err := st.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return func() (n int) {
		t.Helper()
		if err := st.DB.QueryRow(`SELECT COUNT(*) FROM payload_write`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
}

// TestLargeSparseMailboxIsCheckedInShortCommands: a mailbox whose UIDs do not form ranges is checked
// over several commands, and only the message that is really gone is removed.
func TestLargeSparseMailboxIsCheckedInShortCommands(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	h := newHarness(t, "")
	const count = 2400
	for i := range count {
		h.f.Add(&gmailtest.Msg{ThrID: 1, Labels: []string{`\Inbox`}, Raw: []byte(fmt.Sprintf("Message-ID: <n%d@example.com>\r\n\r\nHi\r\n", i))})
	}
	convID, _, err := h.st.EnsureConversation(ctx, h.acc.convNativeID("1"), h.acc.ID(), "email_thread")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.st.DB.Exec(`WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO most_item (account_id, conversation_id, kind, native_id, from_me, ts, summary, payload)
		SELECT ?, ?, 'email', 'fixture-' || i, 0, i, 'Hi', json_object('uid', 100 + 3 * i, 'uid_validity', 7, 'seen', json('false'), 'labels', json_array('\Inbox')) FROM n`,
		count-1, h.acc.ID(), convID); err != nil {
		t.Fatal(err)
	}
	const read, gone = 100 + 3*7, 100 + 3*1200
	h.f.SetFlagsQuietly(read, `\Seen`)
	h.f.Expunge(gone)
	c := selectMain(t, ctx, h.acc)
	writes := countPayloadWrites(t, h.st)
	touched := map[int64]bool{}
	if err = h.acc.refreshAllFlags(ctx, c, 7, touched); err != nil {
		t.Fatal(err)
	}
	if n := writes(); n != 1 {
		t.Fatalf("one changed message caused %d payload writes", n)
	}
	if err = h.acc.removeExpunged(ctx, c, 7, touched); err != nil {
		t.Fatal(err)
	}
	var left, removed int
	if err = h.st.DB.QueryRow(`SELECT COUNT(*), COUNT(*) FILTER (WHERE json_extract(payload, '$.uid') = ?) FROM most_item`, gone).Scan(&left, &removed); err != nil {
		t.Fatal(err)
	}
	if left != count-1 || removed != 0 {
		t.Fatalf("%d of %d messages left, the deleted one %d times", left, count, removed)
	}
	if n := h.f.LongestCommand(); n > 8192 {
		t.Fatalf("a command of %d octets", n)
	}
}

// TestOwnUnseenMailKeepsItsServerFlag: the recent and the complete flag refresh agree on the read
// state of the user's own mail, so neither undoes the other.
func TestOwnUnseenMailKeepsItsServerFlag(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	h := newHarness(t, "")
	h.f.Add(&gmailtest.Msg{ThrID: 1, Labels: []string{`\Inbox`, `\Sent`}, Raw: mkMail(me, me, "", "Note", "note@example.com", "", "To myself")})
	if err := syncPass(t, h.acc); err != nil {
		t.Fatal(err)
	}
	c := selectMain(t, ctx, h.acc)
	refresh := func() {
		t.Helper()
		touched := map[int64]bool{}
		if err := h.acc.refreshRecentFlags(ctx, c, 7, touched); err != nil {
			t.Fatal(err)
		}
		if err := h.acc.refreshAllFlags(ctx, c, 7, touched); err != nil {
			t.Fatal(err)
		}
	}
	refresh()
	writes := countPayloadWrites(t, h.st)
	refresh()
	if n := writes(); n != 0 {
		t.Fatalf("an unchanged message was written %d times", n)
	}
	if p := storedPayload(t, h.st, h.acc.itemNativeID("note@example.com", "")); p == nil || p.Seen {
		t.Fatalf("the server's flag was not kept: %+v", p)
	}
	if conv := h.conv(1); conv.UnreadCount != 0 {
		t.Fatalf("the user's own mail counts as unread: %d", conv.UnreadCount)
	}
}

// TestSecondCopyDoesNotAlternateWithTheFirst: an item stored for two copies of one message follows
// the newest copy, whatever order the server lists them in.
func TestSecondCopyDoesNotAlternateWithTheFirst(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, "")
	older := &meta{uid: 21, thrid: "5", msgid: "5", messageID: "copy@example.com", labels: []string{inboxLabel}, flags: []string{imap.SeenFlag}}
	newer := &meta{uid: 24, thrid: "5", msgid: "6", messageID: "copy@example.com", labels: []string{inboxLabel}}
	if _, err := h.acc.storeMessage(ctx, older, mkMail("alice@example.com", me, "", "Copy", older.messageID, "", "Hello"), false, true, 7); err != nil {
		t.Fatal(err)
	}
	check := func(uid uint32, seen bool, list ...*meta) {
		t.Helper()
		if err := h.acc.applyFlags(ctx, list, 7, map[int64]bool{}); err != nil {
			t.Fatal(err)
		}
		if p := storedPayload(t, h.st, h.acc.itemNativeID("copy@example.com", "")); p.UID != uid || p.Seen != seen {
			t.Fatalf("the item follows UID %d, seen %v; want %d, %v", p.UID, p.Seen, uid, seen)
		}
	}
	check(24, false, older, newer)
	writes := countPayloadWrites(t, h.st)
	check(24, false, older, newer)
	check(24, false, newer, older)
	if n := writes(); n != 0 {
		t.Fatalf("unchanged copies caused %d writes", n)
	}
	// The newer copy is gone from the server: the item follows the one that is left.
	check(21, true, older)
}

func TestExpungeRenumbersPendingFlagChanges(t *testing.T) {
	a := newHarness(t, "").acc
	for _, seq := range []uint32{2, 5, 9} {
		a.noteUpdate(&client.MessageUpdate{Message: &imap.Message{SeqNum: seq}})
	}
	a.noteUpdate(&client.ExpungeUpdate{SeqNum: 5})
	a.noteUpdate(&client.ExpungeUpdate{SeqNum: 1})
	if got := a.takeFlagSeqs(6); !slices.Equal(got, []uint32{1}) {
		t.Fatalf("within 6 messages: %v", got)
	}
	a.noteUpdate(&client.MessageUpdate{Message: &imap.Message{SeqNum: 9}})
	a.noteUpdate(&client.ExpungeUpdate{SeqNum: 3})
	if got := a.takeFlagSeqs(8); !slices.Equal(got, []uint32{8}) {
		t.Fatalf("after the first was removed: %v", got)
	}
	if got := a.takeFlagSeqs(8); len(got) != 0 {
		t.Fatalf("taken twice: %v", got)
	}
}

// TestFlagChangeOfAnOldMessageSurvivesAFullPass: a change the server announces for a message older
// than the 30-day window is applied when the pass it wakes is a full one.
func TestFlagChangeOfAnOldMessageSurvivesAFullPass(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	h := newHarness(t, "")
	uid := h.f.Add(&gmailtest.Msg{ThrID: 1, Labels: []string{`\Inbox`}, Date: time.Now().Add(-60 * 24 * time.Hour),
		Raw: mkMail("alice@example.com", me, "", "Old", "old@example.com", "", "From two months ago")})
	if err := syncPass(t, h.acc); err != nil {
		t.Fatal(err)
	}
	c := selectMain(t, ctx, h.acc)
	h.acc.lastAllFlags = time.Now()
	h.f.SetFlagsQuietly(uid, `\Seen`)
	h.acc.noteUpdate(&client.MessageUpdate{Message: &imap.Message{SeqNum: 1}})
	if err := h.acc.sync(ctx, c, true); err != nil {
		t.Fatal(err)
	}
	if n := h.conv(1).UnreadCount; n != 0 {
		t.Fatalf("still %d unread", n)
	}
}

// TestStoreAfterTheServerClosesTheMailbox: a server that says goodbye while a pass runs ends the pass
// with an error.
func TestStoreAfterTheServerClosesTheMailbox(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, "")
	h.f.Add(&gmailtest.Msg{ThrID: 1, Raw: mkMail("alice@example.com", me, "", "Hi", "hi@example.com", "", "Hello")})
	c := selectMain(t, ctx, h.acc)
	if err := c.Logout(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the mailbox to close", func() bool { return c.Mailbox() == nil })
	if _, err := h.acc.storeNew(ctx, c, []*meta{{uid: 100, messageID: "hi@example.com", size: 10}}, false, 7, map[int64]bool{}, nil); err == nil {
		t.Fatal("storing over a closed connection succeeded")
	}
}

// TestStoppingAnAccountDoesNotWaitForAGreeting: ending the account's context gives up on a server
// that accepts the connection and never greets.
func TestStoppingAnAccountDoesNotWaitForAGreeting(t *testing.T) {
	h := newHarness(t, "")
	h.f.StallNewConnections(true)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { h.acc.Run(ctx); close(done) }()
	waitFor(t, "the connection", func() bool { return h.f.Conns() == 1 })
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		h.f.Drop()
		<-done
		t.Fatal("the account kept waiting for a greeting")
	}
}

// TestCancelledLookbackDoesNotWaitForItsSearch: a lookback ends with its context although the server
// has not answered its search.
func TestCancelledLookbackDoesNotWaitForItsSearch(t *testing.T) {
	h := newHarness(t, "")
	h.f.StallSearches(true)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := h.acc.Lookback(ctx, 180, 300)
		done <- err
	}()
	waitFor(t, "the search", func() bool { return len(h.f.Searches()) == 1 })
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a cancelled lookback reported success")
		}
	case <-time.After(3 * time.Second):
		h.f.Drop()
		<-done
		t.Fatal("the lookback kept waiting for its search")
	}
}

// TestDraftBodiesAreDownloadedOnce: listing the drafts again reads only what is new, and still
// reports the current list.
func TestDraftBodiesAreDownloadedOnce(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, "")
	list := func() []string {
		t.Helper()
		drafts, _, err := h.acc.ListDrafts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, d := range drafts {
			if d.UID == 0 || d.ThrID == "" || d.Date.IsZero() {
				t.Fatalf("incomplete draft: %+v", d)
			}
			out = append(out, d.Subject+": "+d.Text)
		}
		return out
	}
	bodies := func() (n int) {
		for _, item := range h.f.FetchItems() {
			if len(item) > 10 && item[:10] == "BODY.PEEK[" {
				n++
			}
		}
		return n
	}
	h.f.AddDraft(&gmailtest.Msg{Labels: []string{`\Draft`}, Raw: mkMail(me, "bob@example.com", "", "Lunch", "d1@example.com", "", "Noon?")})
	want := []string{"Lunch: Noon?"}
	for range 2 {
		if got := list(); !slices.Equal(got, want) {
			t.Fatalf("drafts %q", got)
		}
	}
	if n := bodies(); n != 1 {
		t.Fatalf("one draft was downloaded %d times", n)
	}
	h.f.AddDraft(&gmailtest.Msg{Labels: []string{`\Draft`}, Raw: mkMail(me, "carol@example.com", "", "Dinner", "d2@example.com", "", "Seven?")})
	if got := list(); !slices.Equal(got, append(want, "Dinner: Seven?")) {
		t.Fatalf("drafts %q", got)
	}
	if n := bodies(); n != 2 {
		t.Fatalf("a new draft made %d downloads in all", n)
	}
}

// TestQueuedActionsOutlastAnOlderSnapshot: a refresh that read the server before the user's star,
// archive and label change were sent keeps all of them.
func TestQueuedActionsOutlastAnOlderSnapshot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	h := newHarness(t, "")
	uid := h.f.Add(&gmailtest.Msg{ThrID: 1, Labels: []string{`\Inbox`, "Work"}, Raw: mkMail("alice@example.com", me, "", "Plans", "q1@example.com", "", "Hi")})
	if err := syncPass(t, h.acc); err != nil {
		t.Fatal(err)
	}
	c := selectMain(t, ctx, h.acc)
	conv := h.conv(1).ID
	for _, action := range []string{ActionStar, ActionArchive, ActionUnlabel} {
		if err := h.acc.Action(ctx, conv, 0, action, "Work"); err != nil {
			t.Fatal(err)
		}
	}
	refresh := func(step string) {
		t.Helper()
		for name, run := range map[string]func(context.Context, *client.Client, uint32, map[int64]bool) error{
			"recent": h.acc.refreshRecentFlags, "all": h.acc.refreshAllFlags,
		} {
			touched := map[int64]bool{conv: true}
			if err := run(ctx, c, 7, touched); err != nil {
				t.Fatal(err)
			}
			if err := h.acc.finishConversations(ctx, touched); err != nil {
				t.Fatal(err)
			}
			if p := storedPayload(t, h.st, h.acc.itemNativeID("q1@example.com", "")); !p.Starred || len(p.Labels) != 0 || !h.conv(1).Archived {
				t.Fatalf("%s: the %s refresh undid the actions: starred %v, labels %q", step, name, p.Starred, p.Labels)
			}
		}
	}
	refresh("queued")
	if err := h.acc.flushOps(ctx, c); err != nil {
		t.Fatal(err)
	}
	if labels, flags := h.f.LabelsOf(uid), h.f.FlagsOf(uid); len(labels) != 0 || !slices.Contains(flags, imap.FlaggedFlag) {
		t.Fatalf("the server has labels %q, flags %q", labels, flags)
	}
	refresh("sent")
	// Once the changes are sent, the server's state counts again.
	h.f.SetLabels(uid, `\Inbox`)
	touched := map[int64]bool{}
	if err := h.acc.refreshRecentFlags(ctx, c, 7, touched); err != nil {
		t.Fatal(err)
	}
	if err := h.acc.finishConversations(ctx, touched); err != nil {
		t.Fatal(err)
	}
	if h.conv(1).Archived {
		t.Fatal("an email moved back to the Inbox elsewhere stayed archived")
	}
}

// TestQueuedArchiveOutlastsAnOlderSnapshot: an email the user archived stays archived although the
// Inbox still lists it until the queued move is sent.
func TestQueuedArchiveOutlastsAnOlderSnapshot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	h := newOutlookHarness(t, "", nil)
	h.f.Add(&gmailtest.Msg{Raw: mkMail("alice@example.com", outlookMe, "", "Plans", "q2@example.com", "", "Hi")})
	if err := syncPass(t, h.acc); err != nil {
		t.Fatal(err)
	}
	c := selectMain(t, ctx, h.acc)
	if err := h.acc.Action(ctx, h.convOf("q2@example.com").ID, 0, ActionArchive, ""); err != nil {
		t.Fatal(err)
	}
	touched := map[int64]bool{}
	if err := h.acc.refreshRecentFlags(ctx, c, 7, touched); err != nil {
		t.Fatal(err)
	}
	if err := h.acc.finishConversations(ctx, touched); err != nil {
		t.Fatal(err)
	}
	if p := storedPayload(t, h.st, h.acc.itemNativeID("q2@example.com", "")); p.UID != 0 || len(p.Labels) != 0 || !h.convOf("q2@example.com").Archived {
		t.Fatalf("the refresh put the archived email back: UID %d, labels %q", p.UID, p.Labels)
	}
}

// TestInterruptedPassFinishesTheThreadsItStored: a connection lost after new mail was stored and the
// checkpoint moved past it still leaves that mail counted as unread.
func TestInterruptedPassFinishesTheThreadsItStored(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	h := newHarness(t, "")
	h.f.Add(&gmailtest.Msg{ThrID: 1, Labels: []string{`\Inbox`}, Raw: mkMail("alice@example.com", me, "", "First", "p1@example.com", "", "Hi")})
	if err := syncPass(t, h.acc); err != nil {
		t.Fatal(err)
	}
	h.f.Add(&gmailtest.Msg{ThrID: 2, Labels: []string{`\Inbox`}, Raw: mkMail("alice@example.com", me, "", "Second", "p2@example.com", "", "Hello")})
	h.f.StallSearches(true)
	c := selectMain(t, ctx, h.acc)
	done := make(chan error, 1)
	go func() { done <- h.acc.sync(ctx, c, true) }()
	waitFor(t, "the pass to refresh flags", func() bool { return len(h.f.Searches()) == 1 })
	h.f.Drop()
	if err := <-done; err == nil {
		t.Fatal("a pass whose connection dropped succeeded")
	}
	if n := h.conv(2).UnreadCount; n != 1 {
		t.Fatalf("the new thread has %d unread", n)
	}
}
