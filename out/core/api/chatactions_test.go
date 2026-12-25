package api

import (
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/localmx"
	"most/core/store"
)

// A live location share runs until its chat is deleted, which sends the network's stop
// (location-sharing.md "Sending"). Muting or unmuting the chat leaves it running.
func TestChatActionsLiveShareEndsWithDeletedChatNotMute(t *testing.T) {
	c, fakes := liveTestCore(t)
	ctx := c.ctx
	const account = "telegram:1"
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	chat := func(portal string) int64 {
		t.Helper()
		room := localmx.RoomIDFor("telegram", networkid.PortalKey{ID: networkid.PortalID(portal), Receiver: "1"})
		convID, _, err := c.Store.EnsureConversation(ctx, string(room), account, "dm")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = c.beginLiveShare(liveTo("telegram", convID, portal), 45, -75, time.Hour); err != nil {
			t.Fatal(err)
		}
		return convID
	}
	alice, bob := chat("tg-alice"), chat("tg-bob")

	for _, muted := range []bool{true, false} {
		if err := c.muteChat(alice, muted); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, stops := fakes["telegram"].count(); stops != 0 || len(c.listLiveShares()) != 2 {
		t.Fatalf("muting ended a share: %d stops, %d shares left", stops, len(c.listLiveShares()))
	}

	if err := c.deleteChat(alice); err != nil {
		t.Fatal(err)
	}
	left := c.listLiveShares()
	if len(left) != 1 || left[0].ConversationID != bob {
		t.Fatalf("only the other chat's share is left: %+v", left)
	}
	fake := fakes["telegram"]
	fake.mu.Lock()
	stops := append([]string(nil), fake.stops...)
	fake.mu.Unlock()
	if len(stops) != 1 || stops[0] != "msg-tg-alice" {
		t.Fatalf("the deleted chat's share sends its stop: %v", stops)
	}
	if conv, err := c.Store.GetConversation(ctx, alice); err != nil || conv != nil {
		t.Fatalf("deleted chat = %+v, %v", conv, err)
	}
}
