package localmx

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// conversationSink counts the announcements of each conversation.
type conversationSink struct {
	NopSink
	mu      sync.Mutex
	changed map[int64]int
}

func (s *conversationSink) ConversationChanged(_ context.Context, conversationID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changed[conversationID]++
}

func (s *conversationSink) count(conversationID int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed[conversationID]
}

// Creating a room saves its name and one member event per member. The UI hears about the new
// conversation once, when the room is complete, not once per saved state event.
func TestCreateRoomAnnouncesTheConversationOnce(t *testing.T) {
	ctx := context.Background()
	c, _ := newTestConnector(t)
	sink := &conversationSink{changed: map[int64]int{}}
	c.Sink = sink
	members := []id.UserID{OwnerMXID}
	for i := range 40 {
		members = append(members, c.GhostIntent(networkid.UserID(fmt.Sprintf("member%d", i))).GetMXID())
	}
	room, err := c.BotIntent().CreateRoom(ctx, &mautrix.ReqCreateRoom{
		BeeperLocalRoomID:    c.GenerateDeterministicRoomID(networkid.PortalKey{ID: "group1", Receiver: "1613555"}),
		Name:                 "Climbing",
		BeeperInitialMembers: members,
	})
	if err != nil {
		t.Fatal(err)
	}
	convID := mustConv(t, c, room)
	if ids, err := c.Store.ConversationIdentities(ctx, convID); err != nil || len(ids) != 40 {
		t.Fatalf("participants = %d, %v", len(ids), err)
	}
	if conv, err := c.Store.GetConversation(ctx, convID); err != nil || conv.Title != "Climbing" {
		t.Fatalf("conversation = %+v, %v", conv, err)
	}
	if got := sink.count(convID); got != 1 {
		t.Fatalf("creating the room announced the conversation %d times, want once", got)
	}
	// A later change of the room's state is announced as it happens.
	if _, err = c.BotIntent().SendState(ctx, room, event.StateRoomName, "",
		&event.Content{Parsed: &event.RoomNameEventContent{Name: "Bouldering"}}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := sink.count(convID); got != 2 {
		t.Fatalf("a later rename was announced %d times in total, want 2", got)
	}
}
