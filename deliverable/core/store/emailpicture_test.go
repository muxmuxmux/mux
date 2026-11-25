package store

import (
	"context"
	"testing"
)

// TestEmailThreadShowsSenderPicture (views.md "Hub rows"): a standalone or several-people email
// thread without a picture of its own shows its newest other sender's person picture (here a sender
// logo) on the hub row and in the chat header; the user's own reply does not count, and a sender
// without a picture leaves letters.
func TestEmailThreadShowsSenderPicture(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	_ = s.UpsertAccount(ctx, &Account{ID: "gmail:1", Kind: "email", Network: "gmail"})
	person := func(addr, avatar string) int64 {
		t.Helper()
		idn, _, err := s.EnsureIdentity(ctx, "gmail", addr, "")
		if err != nil {
			t.Fatal(err)
		}
		res, err := s.DB.Exec(`INSERT INTO most_person (display_name, avatar) VALUES (?, ?)`, addr, avatar)
		if err != nil {
			t.Fatal(err)
		}
		pid, _ := res.LastInsertId()
		if _, err = s.DB.Exec(`INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (?, ?, 'auto')`, pid, idn); err != nil {
			t.Fatal(err)
		}
		return idn
	}
	brand := person("noreply@brand.example", "mxc://most.local/brand-icon")
	alice := person("alice@mail.example", "mxc://most.local/alice")
	plain := person("bob@mail.example", "")

	thread := func(native, kind string, items ...*Item) int64 {
		t.Helper()
		conv, _, err := s.EnsureConversation(ctx, native, "gmail:1", "email_thread")
		if err != nil {
			t.Fatal(err)
		}
		if err = s.SetConversationThread(ctx, conv, kind, nil); err != nil {
			t.Fatal(err)
		}
		for i, it := range items {
			it.AccountID, it.ConversationID, it.Kind, it.NativeID = "gmail:1", conv, "email", native+string(rune('a'+i))
			if _, err = s.InsertItem(ctx, it, false); err != nil {
				t.Fatal(err)
			}
		}
		return conv
	}
	notice := thread("<n@brand.example>", "standalone", &Item{TS: 1000, Summary: "Security alert", SenderIdentityID: &brand},
		&Item{TS: 2000, Summary: "thanks", FromMe: true})
	several := thread("<g@mail.example>", "group", &Item{TS: 1000, Summary: "hi", SenderIdentityID: &plain},
		&Item{TS: 3000, Summary: "re: hi", SenderIdentityID: &alice})
	none := thread("<b@mail.example>", "standalone", &Item{TS: 4000, Summary: "hello", SenderIdentityID: &plain})

	threads, err := s.ListThreads(ctx, HubFilter{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]string{}
	for _, th := range threads {
		got[th.ConversationID] = th.Avatar
	}
	want := map[int64]string{notice: "mxc://most.local/brand-icon", several: "mxc://most.local/alice", none: ""}
	for conv, w := range want {
		if got[conv] != w {
			t.Errorf("hub row of conversation %d: avatar %q, want %q", conv, got[conv], w)
		}
		c, err := s.GetConversation(ctx, conv)
		if err != nil {
			t.Fatal(err)
		}
		if p := s.ChatPicture(ctx, c); p != w {
			t.Errorf("chat header of conversation %d: %q, want %q", conv, p, w)
		}
	}
}
