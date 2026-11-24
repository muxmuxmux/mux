package localmx

import (
	"context"
	"testing"
	"time"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// TestBridgeInfoKeepsTheRequestFlag checks requests.md: a room created as a message request starts
// as one, and the conversation follows the m.bridge flag when bridgev2 resends it.
func TestBridgeInfoKeepsTheRequestFlag(t *testing.T) {
	ctx := context.Background()
	c, _ := newTestConnector(t)
	var seen []bool
	c.RequestChanged = func(_ context.Context, _ int64, request bool) { seen = append(seen, request) }
	key := networkid.PortalKey{ID: "4917000000001@s.whatsapp.net", Receiver: "491700"}
	stranger := c.GhostIntent("4917000000001")
	info := func(request bool) *event.Event {
		empty := ""
		return &event.Event{Type: event.StateBridge, StateKey: &empty, Content: event.Content{Parsed: &event.BridgeEventContent{
			Channel: event.BridgeInfoSection{ID: string(key.ID), MessageRequest: request}}}}
	}
	room, err := c.BotIntent().CreateRoom(ctx, &mautrix.ReqCreateRoom{
		BeeperLocalRoomID:    c.GenerateDeterministicRoomID(key),
		IsDirect:             true,
		BeeperInitialMembers: []id.UserID{OwnerMXID, stranger.GetMXID()},
		InitialState:         []*event.Event{info(true)},
	})
	if err != nil {
		t.Fatal(err)
	}
	convID, _, _ := c.Store.ConversationIDByNativeID(ctx, string(room))
	if conv, _ := c.Store.GetConversation(ctx, convID); conv == nil || !conv.Request {
		t.Fatalf("new room = %+v, want a message request", conv)
	}
	// Accepted (here or on another device): bridgev2 resends m.bridge without the flag.
	if _, err = c.BotIntent().SendState(ctx, room, event.StateBridge, "", &event.Content{Parsed: info(false).Content.Parsed}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if conv, _ := c.Store.GetConversation(ctx, convID); conv.Request {
		t.Fatal("the flag stayed after m.bridge cleared it")
	}
	if len(seen) != 2 || !seen[0] || seen[1] {
		t.Fatalf("RequestChanged calls = %v, want [true false]", seen)
	}
}
