package api

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"most/core/store"
)

func TestChannelReactionRosterKeepsExactActorsVariantsAndScope(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	const account, other = "slack:fixture", "slack:other"
	for _, owner := range []string{account, other} {
		if err := c.Store.UpsertAccount(ctx, &store.Account{ID: owner, Kind: "chat", Network: "slack"}); err != nil {
			t.Fatal(err)
		}
	}
	chat := func(native, owner string) int64 {
		t.Helper()
		conv, _, err := c.Store.EnsureConversation(ctx, native, owner, "group")
		if err != nil {
			t.Fatal(err)
		}
		return conv
	}
	conv := chat("fixture-room", account)
	otherConv := chat("other-room", other)
	identity := func(native, name string) *int64 {
		t.Helper()
		id, _, err := c.Store.EnsureIdentity(ctx, "slack", native, "")
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Store.SetIdentityName(ctx, id, name); err != nil {
			t.Fatal(err)
		}
		return &id
	}
	alice := identity("alice-fixture", "Alice")
	bob := identity("bob-fixture", "Bob")
	removed := identity("removed-fixture", "Removed")
	stamp := time.Now().UnixMilli()
	insert := func(it *store.Item) {
		t.Helper()
		it.Kind, it.TS = "message", stamp
		if it.AccountID == "" {
			it.AccountID = account
		}
		if it.ConversationID == 0 {
			it.ConversationID = conv
		}
		if it.Payload == nil {
			it.Payload = json.RawMessage("{}")
		}
		stamp++
		if ok, err := c.Store.InsertItem(ctx, it, false); err != nil || !ok {
			t.Fatalf("insert %s: %v, %v", it.NativeID, ok, err)
		}
	}
	first, second := &store.Item{NativeID: "$first"}, &store.Item{NativeID: "$second"}
	private := &store.Item{NativeID: "$outside", ConversationID: otherConv, AccountID: other}
	for _, msg := range []*store.Item{first, second, private} {
		insert(msg)
	}
	react := func(id, target, key string, actor *int64) {
		t.Helper()
		insert(&store.Item{NativeID: id, RelatesTo: target, RelationType: "reaction",
			Summary: key, SenderIdentityID: actor})
	}
	react("$alice", first.NativeID, "👍", alice)
	react("$bob", first.NativeID, "👍", bob)
	react("$alice-album", second.NativeID, "👍", alice)
	react("$missing-name", second.NativeID, "👍", nil)
	react("$removed", first.NativeID, "👍", removed)
	insert(&store.Item{NativeID: "$removal", RelatesTo: "$removed", RelationType: "redaction"})
	insert(&store.Item{NativeID: "$own", RelatesTo: first.NativeID, RelationType: "reaction", Summary: "👍", FromMe: true})
	insert(&store.Item{NativeID: "$own-echo", RelatesTo: first.NativeID, RelationType: "reaction", Summary: "👍", FromMe: true})
	insert(&store.Item{NativeID: "$pending", RelatesTo: first.NativeID, RelationType: "reaction", Summary: "💚",
		SendStatus: "pending", FromMe: true})
	insert(&store.Item{NativeID: "$other-account", RelatesTo: first.NativeID, RelationType: "reaction", Summary: "🚫",
		AccountID: other, SenderIdentityID: removed})
	react("$heart-display-variant", first.NativeID, "❤️", alice)
	react("$heart-text-variant", second.NativeID, "❤", bob)
	insert(&store.Item{NativeID: "$custom", RelatesTo: first.NativeID, RelationType: "reaction",
		Summary: "mxc://most.local/fixture", SenderIdentityID: bob,
		Payload: json.RawMessage(`{"com.beeper.reaction.shortcode":"fixture"}`)})
	insert(&store.Item{NativeID: "$private-reaction", RelatesTo: "$outside", RelationType: "reaction", Summary: "🚫",
		ConversationID: otherConv, AccountID: other, SenderIdentityID: removed})

	params := map[string]any{"conversation_id": conv, "item_ids": []int64{first.ID, second.ID, private.ID}, "profile_id": store.EverythingProfile}
	var rows []store.ReactionRoster
	if err := json.Unmarshal(call(t, c, "channel.reactions", params), &rows); err != nil {
		t.Fatal(err)
	}
	byKey := make(map[string]store.ReactionRoster)
	for _, row := range rows {
		byKey[row.Key] = row
	}
	thumb := byKey["👍"]
	names := []string{}
	for _, person := range thumb.People {
		names = append(names, person.Name)
	}
	if len(rows) != 4 || thumb.Count != 5 || !thumb.NamesUnavailable || !slices.Equal(names, []string{"Alice", "Bob", "You"}) {
		t.Fatalf("unexpected scoped buckets: %+v", rows)
	}
	if byKey["❤"].People[0].Name != "Bob" || byKey["❤️"].People[0].Name != "Alice" ||
		byKey["mxc://most.local/fixture"].Shortcode != "fixture" {
		t.Fatalf("emoji variant or custom label collapsed: %+v", rows)
	}
	profile, err := c.Store.CreateProfile(ctx, "Different scope", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SetAccountMember(ctx, profile.ID, other, true); err != nil {
		t.Fatal(err)
	}
	params["profile_id"] = profile.ID
	if reason := callErr(c, "channel.reactions", params); !strings.Contains(reason, "outside the active profile") {
		t.Fatalf("another profile could read the roster: %q", reason)
	}
}

func TestChannelReactionRosterShowsOnlyKnownPeopleForGitHubTotals(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	const account = "github:fixture"
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: "github"}); err != nil {
		t.Fatal(err)
	}
	conv, _, err := c.Store.EnsureConversation(ctx, "fixture-github-thread", account, "thread")
	if err != nil {
		t.Fatal(err)
	}
	it := &store.Item{AccountID: account, ConversationID: conv, Kind: "github", NativeID: "fixture-comment",
		TS: time.Now().UnixMilli(), Payload: json.RawMessage(`{"reactions":{"+1":3,"heart":1},"my_reactions":{"+1":""}}`)}
	if ok, err := c.Store.InsertItem(ctx, it, false); err != nil || !ok {
		t.Fatalf("insert fixture: %v %v", ok, err)
	}
	var roster []store.ReactionRoster
	if err := json.Unmarshal(call(t, c, "channel.reactions", map[string]any{"conversation_id": conv,
		"item_ids": []int64{it.ID}, "profile_id": store.EverythingProfile}), &roster); err != nil {
		t.Fatal(err)
	}
	if len(roster) != 2 || roster[0].Key != "+1" || roster[0].Count != 3 || len(roster[0].People) != 1 ||
		!roster[0].People[0].FromMe || !roster[0].NamesUnavailable || roster[1].Count != 1 ||
		len(roster[1].People) != 0 || !roster[1].NamesUnavailable {
		t.Fatalf("aggregate totals implied unavailable names: %+v", roster)
	}
}
