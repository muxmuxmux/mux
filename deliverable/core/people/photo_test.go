package people

import (
	"testing"

	"most/core/store"
)

// TestChosenPhoto: a chosen identity photo wins over the network order, follows that identity's
// picture, survives a split of another identity, and Automatic restores the default; a photo of the
// user's own wins too (people.md "Person name and picture").
func TestChosenPhoto(t *testing.T) {
	f := newFixture(t)
	wa := f.ident("whatsapp", "16135550123", "Nadja", "phone:+16135550123")
	tg := f.ident("telegram", "42", "Nadja", "phone:+16135550123")
	sig := f.ident("signal", "abc", "Nadja", "phone:+16135550123")
	setAvatar := func(id int64, uri string) {
		t.Helper()
		if _, err := f.s.DB.Exec(`UPDATE most_identity SET avatar = ? WHERE id = ?`, uri, id); err != nil {
			t.Fatal(err)
		}
	}
	setAvatar(wa, "mxc://x/wa")
	setAvatar(tg, "mxc://x/tg")
	setAvatar(sig, "mxc://x/sig")
	f.recompute()
	pid := f.personOf(wa)
	if got := f.person(pid).Avatar; got != "mxc://x/wa" {
		t.Fatalf("automatic = %q", got)
	}
	if err := f.s.SetPersonPhoto(f.ctx, pid, &store.PhotoChoice{Identity: "telegram/42"}); err != nil {
		t.Fatal(err)
	}
	f.recompute()
	if got := f.person(pid).Avatar; got != "mxc://x/tg" {
		t.Fatalf("chosen = %q", got)
	}
	// The chosen identity's new picture follows; another network's update does not replace it.
	setAvatar(tg, "mxc://x/tg2")
	setAvatar(wa, "mxc://x/wa2")
	f.recompute()
	if got := f.person(pid).Avatar; got != "mxc://x/tg2" {
		t.Fatalf("after updates = %q", got)
	}
	// Splitting another identity off keeps the choice.
	if _, _, err := f.e.Split(f.ctx, pid, []int64{sig}); err != nil {
		t.Fatal(err)
	}
	pid = f.personOf(wa)
	if got := f.person(pid).Avatar; got != "mxc://x/tg2" {
		t.Fatalf("after split = %q", got)
	}
	// The user's own photo.
	if err := f.s.SetPersonPhoto(f.ctx, pid, &store.PhotoChoice{Blob: "mxc://most.local/own"}); err != nil {
		t.Fatal(err)
	}
	f.recompute()
	if got := f.person(pid).Avatar; got != "mxc://most.local/own" {
		t.Fatalf("own = %q", got)
	}
	// Automatic.
	if err := f.s.SetPersonPhoto(f.ctx, pid, nil); err != nil {
		t.Fatal(err)
	}
	f.recompute()
	if got := f.person(pid).Avatar; got != "mxc://x/wa2" {
		t.Fatalf("automatic again = %q", got)
	}
	if c, _ := f.s.PersonPhoto(f.ctx, pid); c != nil {
		t.Errorf("choice after Automatic = %+v", c)
	}
	// An identity that is not the person's is refused.
	if err := f.s.SetPersonPhoto(f.ctx, pid, &store.PhotoChoice{Identity: "signal/abc"}); err == nil {
		t.Error("another person's picture was accepted")
	}
}

// TestGroupPhoto: a group thread's chosen photo shows on its hub row, and Automatic restores the
// conversation's picture (views.md "Choose photo").
func TestGroupPhoto(t *testing.T) {
	f := newFixture(t)
	ctx := f.ctx
	_ = f.s.UpsertAccount(ctx, &store.Account{ID: "wa", Kind: "chat", Network: "whatsapp"})
	conv, _, _ := f.s.EnsureConversation(ctx, "!family", "wa", "group")
	_, _ = f.s.InsertItem(ctx, &store.Item{AccountID: "wa", ConversationID: conv, Kind: "message", NativeID: "!family/m", TS: 10, Summary: "x"}, false)
	if _, err := f.s.DB.Exec(`UPDATE most_conversation SET avatar = 'mxc://x/fam' WHERE id = ?`, conv); err != nil {
		t.Fatal(err)
	}
	f.recompute()
	avatar := func() string {
		t.Helper()
		threads, err := f.s.ListThreads(ctx, store.HubFilter{})
		if err != nil || len(threads) != 1 {
			t.Fatalf("threads = %v, %v", threads, err)
		}
		return threads[0].Avatar
	}
	if got := avatar(); got != "mxc://x/fam" {
		t.Fatalf("automatic = %q", got)
	}
	if err := f.s.SetGroupPhoto(ctx, []string{"!family"}, &store.PhotoChoice{Blob: "mxc://most.local/own"}); err != nil {
		t.Fatal(err)
	}
	if got := avatar(); got != "mxc://most.local/own" {
		t.Fatalf("chosen = %q", got)
	}
	if err := f.s.SetGroupPhoto(ctx, []string{"!family"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := avatar(); got != "mxc://x/fam" {
		t.Fatalf("automatic again = %q", got)
	}
}
