package api

import (
	"encoding/json"
	"fmt"
	"testing"

	"most/core/store"
)

func TestAvatarBackfillCandidatesPageAndRequireExactSource(t *testing.T) {
	c, _ := newBareCore(t)
	const account = "linkedin:fixture"
	const otherAccount = "linkedin:other"
	for _, a := range []string{account, otherAccount} {
		if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: a, Kind: "chat", Network: "linkedin"}); err != nil {
			t.Fatal(err)
		}
	}
	add := func(account, origin, native string) int64 {
		t.Helper()
		ids, err := c.Store.ImportIdentities(c.ctx, account, origin, 0, []store.DirectoryEntry{
			{Network: "linkedin", NativeID: native, Name: "Fixture " + native},
		})
		if err != nil {
			t.Fatal(err)
		}
		return ids[0]
	}
	searchOnly := add(account, store.OriginSearch, "search-only")
	other := add(otherAccount, store.OriginDirectory, "other-account")
	hidden := add(account, store.OriginDirectory, "hidden")
	if _, err := c.Store.DB.Exec(`INSERT INTO most_person_mark (network,native_id,mark,ts)
		VALUES ('linkedin','hidden','hidden',1)`); err != nil {
		t.Fatal(err)
	}
	for i := range avatarPageSize + 1 {
		add(account, store.OriginDirectory, fmt.Sprintf("known-%02d", i))
	}
	if _, err := c.people.Recompute(c.ctx); err != nil {
		t.Fatal(err)
	}
	target := &bridgeTarget{network: "linkedin", accountID: account}
	first, err := c.avatarCandidates(c.ctx, target, 0, 0)
	if err != nil || len(first) != avatarPageSize {
		t.Fatalf("first page = %v, err = %v", first, err)
	}
	last := first[len(first)-1].id
	second, err := c.avatarCandidates(c.ctx, target, last, 0)
	if err != nil || len(second) != 1 || second[0].id <= last {
		t.Fatalf("second page = %v, err = %v", second, err)
	}
	for _, item := range append(first, second...) {
		if item.id == searchOnly || item.id == other || item.id == hidden {
			t.Fatalf("ineligible source in page: %+v", item)
		}
	}
}

func TestVisibleMessengerAvatarRestoreUsesProfileAndEmitsConversationChange(t *testing.T) {
	c, events := newBareCore(t)
	const account = "messenger:fixture"
	room := "!synthetic-group:most.local"
	if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: account, Kind: "chat", Network: "messenger"}); err != nil {
		t.Fatal(err)
	}
	cid, _, err := c.Store.EnsureConversation(c.ctx, room, account, "group")
	if err != nil {
		t.Fatal(err)
	}
	hash, err := c.blobs.Put([]byte("synthetic cached fixture"))
	if err != nil {
		t.Fatal(err)
	}
	uri := string(c.blobs.URI(hash))
	raw, _ := json.Marshal(map[string]string{"url": uri})
	state := &store.StateEvent{RoomID: room, Type: "m.room.avatar", Content: raw, TS: 1}
	if err := c.Store.PutState(c.ctx, state); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		n := 0
		for _, evt := range events() {
			if evt["type"] == "conversation.changed" {
				n++
			}
		}
		return n
	}
	before := count()
	c.prioritizeAvatar(c.ctx, avatarDemand{ConversationID: cid, ProfileID: "outside-fixture"})
	got, err := c.Store.GetConversation(c.ctx, cid)
	if err != nil || got.Avatar != "" || count() != before {
		t.Fatalf("out-of-scope avatar = %v, err = %v", got, err)
	}
	c.prioritizeAvatar(c.ctx, avatarDemand{ConversationID: cid, ProfileID: store.EverythingProfile})
	got, err = c.Store.GetConversation(c.ctx, cid)
	if err != nil || got.Avatar != uri || count() != before+1 {
		t.Fatalf("restored avatar = %v, err = %v, events = %d", got, err, count()-before)
	}
	c.prioritizeAvatar(c.ctx, avatarDemand{ConversationID: cid, ProfileID: store.EverythingProfile})
	if count() != before+1 {
		t.Fatal("cached avatar emitted a redundant invalidation")
	}
}
