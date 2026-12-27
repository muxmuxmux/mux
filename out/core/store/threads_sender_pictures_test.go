package store

import (
	"context"
	"reflect"
	"testing"
)

// An email thread shows the same sender picture however narrowly its row is listed (views.md "Hub
// rows"): alone, by account, among archived threads, and in the whole list.
func TestNarrowListsKeepEmailSenderPictures(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	for _, a := range []string{"gmail:1", "gmail:2"} {
		if err := s.UpsertAccount(ctx, &Account{ID: a, Kind: "email", Network: "gmail"}); err != nil {
			t.Fatal(err)
		}
	}
	sender := func(addr, avatar string) int64 {
		t.Helper()
		id, _, err := s.EnsureIdentity(ctx, "gmail", addr, "")
		if err != nil {
			t.Fatal(err)
		}
		if err = s.SetIdentityAvatar(ctx, id, avatar); err != nil {
			t.Fatal(err)
		}
		return id
	}
	alice := sender("alice@example.com", "mxc://most.local/alice")
	bob := sender("bob@example.com", "mxc://most.local/bob")
	plain := sender("carol@example.com", "")
	thread := func(native, account string, from int64, ts int64) int64 {
		t.Helper()
		conv, _, err := s.EnsureConversation(ctx, native, account, "email_thread")
		if err != nil {
			t.Fatal(err)
		}
		if err = s.SetConversationThread(ctx, conv, "standalone", nil); err != nil {
			t.Fatal(err)
		}
		if _, err = s.InsertItem(ctx, &Item{AccountID: account, ConversationID: conv, Kind: "email", NativeID: native + "/1", TS: ts,
			Summary: "Hello", SenderIdentityID: &from}, true); err != nil {
			t.Fatal(err)
		}
		return conv
	}
	fromAlice := thread("<a@example.com>", "gmail:1", alice, 1_000)
	fromBob := thread("<b@example.com>", "gmail:2", bob, 2_000)
	old := thread("<old@example.com>", "gmail:1", bob, 3_000)
	noPicture := thread("<c@example.com>", "gmail:1", plain, 4_000)
	own := thread("<own@example.com>", "gmail:2", alice, 5_000)
	if _, err := s.DB.Exec(`UPDATE most_conversation SET avatar = 'mxc://most.local/own' WHERE id = ?`, own); err != nil {
		t.Fatal(err)
	}
	if err := s.SetConversationArchived(ctx, old, true); err != nil {
		t.Fatal(err)
	}

	all, err := s.ListThreads(ctx, HubFilter{IncludeArchived: true})
	if err != nil {
		t.Fatal(err)
	}
	whole := map[int64]*Thread{}
	for _, th := range all {
		whole[th.ConversationID] = th
	}
	want := map[int64]string{fromAlice: "mxc://most.local/alice", fromBob: "mxc://most.local/bob", old: "mxc://most.local/bob",
		noPicture: "", own: "mxc://most.local/own"}
	for conv, avatar := range want {
		if th := whole[conv]; th == nil || th.Avatar != avatar {
			t.Fatalf("whole list row of conversation %d = %+v, want avatar %q", conv, th, avatar)
		}
		got, err := s.GetThread(ctx, whole[conv].ID)
		if err != nil || !reflect.DeepEqual(got, whole[conv]) {
			t.Errorf("GetThread of conversation %d = %+v, %v\nwant %+v", conv, got, err, whole[conv])
		}
	}
	narrow := func(name string, f HubFilter, convs ...int64) {
		t.Helper()
		rows, err := s.ListThreads(ctx, f)
		if err != nil || len(rows) != len(convs) {
			t.Fatalf("%s: %d rows, %v; want %d", name, len(rows), err, len(convs))
		}
		for _, th := range rows {
			if avatar, listed := want[th.ConversationID]; !listed || th.Avatar != avatar {
				t.Errorf("%s: conversation %d has avatar %q, want %q", name, th.ConversationID, th.Avatar, avatar)
			}
		}
	}
	narrow("one account", HubFilter{AccountIDs: []string{"gmail:2"}}, own, fromBob)
	narrow("past", HubFilter{PastOnly: true}, old)
	narrow("inbox", HubFilter{}, own, noPicture, fromBob, fromAlice)
}
