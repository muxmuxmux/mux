package api

import (
	"slices"
	"testing"

	"most/core/store"
)

func TestHubSearchFindsExactMailboxContactWithoutDirectConversation(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	home := &store.Account{ID: "gmail:home", Kind: "email", Network: "gmail"}
	work := &store.Account{ID: "outlook:work", Kind: "email", Network: "outlook"}
	for _, account := range []*store.Account{home, work} {
		if err := c.Store.UpsertAccount(ctx, account); err != nil {
			t.Fatal(err)
		}
	}
	profile, err := c.Store.CreateProfile(ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SetAccountMember(ctx, profile.ID, work.ID, true); err != nil {
		t.Fatal(err)
	}

	const address = "alice+news@example.com"
	addPerson := func(account *store.Account, name string) int64 {
		t.Helper()
		identity, _, err := c.Store.EnsureIdentity(ctx, account.Network, address, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Store.SetIdentityName(ctx, identity, name); err != nil {
			t.Fatal(err)
		}
		if err := c.Store.AddIdentityKey(ctx, identity, "email", address); err != nil {
			t.Fatal(err)
		}
		row, err := c.Store.DB.ExecContext(ctx, "INSERT INTO most_person (display_name) VALUES (?)", name)
		if err != nil {
			t.Fatal(err)
		}
		person, err := row.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Store.DB.ExecContext(ctx, "INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (?, ?, 'manual')", person, identity); err != nil {
			t.Fatal(err)
		}
		conv, _, err := c.Store.EnsureConversation(ctx, "mail-"+account.ID, account.ID, "email_thread")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Store.InsertItem(ctx, &store.Item{AccountID: account.ID, ConversationID: conv, Kind: "email",
			NativeID: "message-" + account.ID, SenderIdentityID: &identity, TS: 10}, false); err != nil {
			t.Fatal(err)
		}
		return person
	}
	alice := addPerson(work, "Alice Work")
	other := addPerson(home, "Alice Home")

	for _, tc := range []struct {
		profile, account string
		want             []int64
	}{
		{profile.ID, "", []int64{alice}},
		{profile.ID, work.ID, []int64{alice}},
		{profile.ID, home.ID, nil},
		{store.GlobalProfile, "", []int64{other}},
		{store.EverythingProfile, "", []int64{alice, other}},
	} {
		params := map[string]any{"query": "Alice+News@Example.com", "profile_id": tc.profile}
		if tc.account != "" {
			params["rail"] = map[string]any{"account_ids": []string{tc.account}}
		}
		got := personIDs(hubSearch(t, c, params))
		slices.Sort(got)
		if !slices.Equal(got, tc.want) {
			t.Fatalf("scope %q/%q: people=%v, want %v", tc.profile, tc.account, got, tc.want)
		}
	}
}
