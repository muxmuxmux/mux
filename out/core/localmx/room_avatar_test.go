package localmx

import (
	"context"
	"testing"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

func TestRoomAvatarInitialStateUpdatesAndRemoval(t *testing.T) {
	ctx := context.Background()
	c, _ := newTestConnector(t)
	roomID := RoomIDFor(c.BridgeID, networkid.PortalKey{ID: "fixture-group", Receiver: "fixture"})
	const initial id.ContentURIString = "mxc://most.local/fixture-initial"
	const updated id.ContentURIString = "mxc://most.local/fixture-update"
	makeContent := func(uri id.ContentURIString) event.Content {
		return event.Content{Parsed: &event.RoomAvatarEventContent{URL: uri}}
	}
	intent := c.GhostIntent("fixture-sender")
	_, err := intent.CreateRoom(ctx, &mautrix.ReqCreateRoom{
		BeeperLocalRoomID: roomID,
		InitialState:      []*event.Event{{Type: event.StateRoomAvatar, Content: makeContent(initial)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cid, _, err := c.Store.ConversationIDByNativeID(ctx, string(roomID))
	if err != nil || cid == 0 {
		t.Fatalf("conversation id = %d, %v", cid, err)
	}
	check := func(want id.ContentURIString) {
		t.Helper()
		room, err := c.Store.GetConversation(ctx, cid)
		if err != nil || room.Avatar != string(want) {
			t.Fatalf("conversation avatar = %v, want %q, err = %v", room, want, err)
		}
	}
	check(initial)
	for i, uri := range []id.ContentURIString{updated, ""} {
		content := makeContent(uri)
		if err := c.saveState(ctx, roomID, intent.GetMXID(), event.StateRoomAvatar, "", &content, int64(i+1)); err != nil {
			t.Fatal(err)
		}
		check(uri)
	}
}
