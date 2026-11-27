package api

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"most/core/people"
	"most/core/store"
)

func TestDirectChatOpenKeepsMergedPersonAndGroupInScope(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	personID := broadcastPerson(t, c, "Alice Example", "alice", true)
	first := groupConversation(t, c, "!direct-first:most.local", "First")
	second := groupConversation(t, c, "!direct-second:most.local", "Second")
	if _, err := c.Store.DB.ExecContext(ctx, `UPDATE most_conversation SET thread_group_id = ? WHERE id IN (?, ?)`, first, first, second); err != nil {
		t.Fatal(err)
	}
	open := func(request directChatRequest) directChatTarget {
		t.Helper()
		var target directChatTarget
		if err := json.Unmarshal(call(t, c, "chat.direct_open", request), &target); err != nil {
			t.Fatal(err)
		}
		return target
	}
	if target := open(directChatRequest{ProfileID: store.EverythingProfile, PersonID: personID}); target.PersonID != personID || target.ConversationID != 0 {
		t.Fatalf("person did not open a merged timeline: %+v", target)
	}
	if target := open(directChatRequest{ProfileID: store.EverythingProfile, GroupID: second}); target.GroupID != first || target.ConversationID != 0 {
		t.Fatalf("group alias did not open its merge: %+v", target)
	}
	if target := open(directChatRequest{ProfileID: store.EverythingProfile, ConversationID: second}); target.ConversationID != second || target.GroupID != 0 {
		t.Fatalf("exact group room redirected: %+v", target)
	}
	if _, err := c.openDirectChat(ctx, directChatRequest{ProfileID: "absent", PersonID: personID}); !errors.Is(err, directUnavailable) {
		t.Fatalf("out-of-profile person result: %v", err)
	}
	if _, err := c.openDirectChat(ctx, directChatRequest{ProfileID: "absent", GroupID: second}); !errors.Is(err, directUnavailable) {
		t.Fatalf("out-of-profile group result: %v", err)
	}
}

func TestDirectAddressUsesIdentityDataIndependentlyOfTransport(t *testing.T) {
	c, _ := newBareCore(t)
	input := &people.PersonDetail{PersonSummary: &people.PersonSummary{Identities: []*people.IdentityInfo{
		{ID: 1, Network: "androidcontacts", Phones: []string{"+1 (613) 555-0102"}},
		{ID: 2, Network: "androidcalllog", Phones: []string{"+16135550102"}},
		{ID: 3, Network: "whatsapp", NativeID: "16135550103"},
		{ID: 4, Network: "whatsapp", NativeID: "lid-16135550104"},
		{ID: 5, Network: "linkedin", Emails: []string{"alice@example.com", "not valid"}},
	}}}
	addresses, err := c.directPersonAddresses(c.ctx, input, store.EverythingProfile, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	want := []directAddress{{"phone", "+16135550102", 1}, {"phone", "+16135550103", 3}, {"email", "alice@example.com", 5}}
	if !slices.Equal(addresses, want) {
		t.Fatalf("addresses = %+v, want %+v", addresses, want)
	}
	if supportedDirectAddress("googlechat", directPhone) || supportedDirectAddress("gmessages", directEmail) ||
		!supportedDirectAddress("gmessages", directPhone) {
		t.Fatal("Google Messages and Google Chat destinations were conflated")
	}
	if _, err = c.openAddressRoute(c.ctx, DirectAddressRoute{Network: "androidsms", AccountID: "androidsms:device",
		Address: want[0].value, Kind: directPhone, Action: directHandoff}); err == nil {
		t.Fatal("Android SMS handoff became a direct dispatch route")
	}
}

func TestNewChatSearchIncludesScopedAddressBookWithoutHistory(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	profile, err := c.Store.CreateProfile(ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	identity, _, err := c.Store.EnsureIdentity(ctx, "androidcontacts", "contact-example", "Alice Example")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Store.AddIdentityKey(ctx, identity, "phone", "+16135550102"); err != nil {
		t.Fatal(err)
	}
	if _, err = c.people.Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	options := func(newChat bool) []*people.PersonSummary {
		t.Helper()
		var out []*people.PersonSummary
		if err := json.Unmarshal(call(t, c, "people.search", map[string]any{
			"new_chat": newChat, "query": "Alice Example", "profile_id": profile.ID, "limit": 20,
		}), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := options(false); len(out) != 0 {
		t.Fatalf("legacy profile search changed: %+v", out)
	}
	out := options(true)
	if len(out) != 1 {
		t.Fatalf("saved contact with no history disappeared from New chat: %+v", out)
	}
	p, err := c.people.Person(ctx, out[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	addresses, err := c.directPersonAddresses(ctx, p, profile.ID, nil, false)
	if err != nil || len(addresses) != 1 || addresses[0].value != "+16135550102" {
		t.Fatalf("address book destination: %+v, %v", addresses, err)
	}
}
