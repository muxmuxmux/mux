package api

import (
	"encoding/json"
	"slices"
	"testing"

	"most/core/localmx"
	"most/core/store"

	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"
)

func TestTelegramTopicsStayInTheSameLinkedForumAccountAndProfile(t *testing.T) {
	c, _ := newBareCore(t)
	account := localmx.AccountID("telegram", "fixture")
	other := localmx.AccountID("telegram", "other")
	for _, owner := range []string{account, other} {
		if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: owner, Kind: "chat", Network: "telegram"}); err != nil {
			t.Fatal(err)
		}
	}
	parent := localmx.RoomIDFor("telegram", networkid.PortalKey{ID: "channel:123:-1"})
	add := func(native, title, owner string, canonical bool) int64 {
		t.Helper()
		room := localmx.RoomIDFor("telegram", networkid.PortalKey{ID: networkid.PortalID(native)})
		conv, _, err := c.Store.EnsureConversation(c.ctx, string(room), owner, "group")
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Store.SetConversationTitle(c.ctx, conv, title); err != nil {
			t.Fatal(err)
		}
		payload, err := json.Marshal(event.SpaceParentEventContent{Canonical: canonical, Via: []string{localmx.ServerName}})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Store.PutState(c.ctx, &store.StateEvent{
			RoomID: string(room), StateKey: string(parent), Content: payload, Type: event.StateSpaceParent.Type,
		}); err != nil {
			t.Fatal(err)
		}
		return conv
	}
	general := add("channel:123", "General", account, true)
	topic := add("channel:123:10", "Recipes", account, true)
	hidden := add("channel:123:15", "Hidden", account, true)
	add("channel:123:16", "Removed", account, false)
	add("channel:124:10", "Different forum", account, true)
	add("channel:123:20", "Different account", other, true)
	profile, err := c.Store.CreateProfile(c.ctx, "Fixture family", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SetAccountMember(c.ctx, profile.ID, account, true); err != nil {
		t.Fatal(err)
	}
	if err := c.Store.ExcludeThread(c.ctx, store.ConversationThreadID(hidden), profile.ID, true); err != nil {
		t.Fatal(err)
	}
	var rows []telegramTopic
	if err := json.Unmarshal(call(t, c, "channel.telegram_topics", map[string]any{
		"conversation_id": general, "profile_id": profile.ID,
	}), &rows); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rows, []telegramTopic{{ID: general, Title: "General"}, {ID: topic, Title: "Recipes"}}) {
		t.Fatalf("leaked a sibling's hidden profile, another forum or another account: %+v", rows)
	}
}
