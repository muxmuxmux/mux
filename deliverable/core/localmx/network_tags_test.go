package localmx

import (
	"context"
	"testing"
	"time"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"most/core/store"
)

func tagTestRoom(t *testing.T, c *Connector, user string) (id.RoomID, string) {
	t.Helper()
	ctx := context.Background()
	ghost := c.GhostIntent(networkid.UserID(user))
	room, err := c.BotIntent().CreateRoom(ctx, &mautrix.ReqCreateRoom{
		BeeperLocalRoomID:    c.GenerateDeterministicRoomID(networkid.PortalKey{ID: networkid.PortalID(user + "@s.whatsapp.net"), Receiver: "1613555"}),
		IsDirect:             true,
		BeeperInitialMembers: []id.UserID{OwnerMXID, ghost.GetMXID()},
	})
	if err != nil {
		t.Fatal(err)
	}
	convID, _, err := c.Store.ConversationIDByNativeID(ctx, string(room))
	if err != nil || convID == 0 {
		t.Fatalf("no conversation: %v", err)
	}
	conv, _ := c.Store.GetConversation(ctx, convID)
	return room, store.ThreadIDOf(conv)
}

func isPinned(t *testing.T, c *Connector, thread string) bool {
	t.Helper()
	pins, err := c.Store.PinnedThreads(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, ok := pins[thread]
	return ok
}

func isArchived(t *testing.T, c *Connector, thread string) bool {
	t.Helper()
	arch, err := c.Store.ArchivedThreads(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, ok := arch[thread]
	return ok
}

func TestNetworkTagsApplyOnlyChanges(t *testing.T) {
	ctx := context.Background()
	c, _ := newTestConnector(t)
	owner, _, _ := c.NewUserIntent(ctx, OwnerMXID, "")
	room, thread := tagTestRoom(t, c, "16135550101")

	// First network state: pinned.
	if err := owner.TagRoom(ctx, room, event.RoomTagFavourite, true); err != nil {
		t.Fatal(err)
	}
	if !isPinned(t, c, thread) {
		t.Fatal("network pin did not pin the thread")
	}
	// The user unpins in mux; a resync repeating the same network state keeps it unpinned.
	if err := c.Store.UnpinThread(ctx, thread); err != nil {
		t.Fatal(err)
	}
	if err := owner.TagRoom(ctx, room, event.RoomTagFavourite, true); err != nil {
		t.Fatal(err)
	}
	if isPinned(t, c, thread) {
		t.Fatal("a repeated network pin overrode the user's unpin")
	}
	// Unpinning and pinning again on the network is a new change and wins.
	_ = owner.TagRoom(ctx, room, "", false)
	_ = owner.TagRoom(ctx, room, event.RoomTagFavourite, true)
	if !isPinned(t, c, thread) {
		t.Fatal("a later network pin did not apply")
	}
	// Network unpin unpins.
	_ = owner.TagRoom(ctx, room, event.RoomTagFavourite, false)
	if isPinned(t, c, thread) {
		t.Fatal("network unpin did not unpin")
	}
	if conv, _ := c.Store.GetConversation(ctx, mustConv(t, c, room)); conv.Pinned {
		t.Fatal("conversation keeps the network pin flag after unpin")
	}

	// Archive follows the same rules.
	_ = owner.TagRoom(ctx, room, event.RoomTagLowPriority, true)
	if !isArchived(t, c, thread) {
		t.Fatal("network archive did not archive the thread")
	}
	_ = c.Store.UnarchiveThread(ctx, thread)
	_ = owner.TagRoom(ctx, room, event.RoomTagLowPriority, true)
	if isArchived(t, c, thread) {
		t.Fatal("a repeated network archive overrode the user's unarchive")
	}
	_ = owner.TagRoom(ctx, room, "", false)
	_ = owner.TagRoom(ctx, room, event.RoomTagLowPriority, true)
	_ = owner.TagRoom(ctx, room, "", false)
	if isArchived(t, c, thread) {
		t.Fatal("network unarchive did not unarchive")
	}
}

func TestNetworkTagFirstStateRespectsUserChoice(t *testing.T) {
	ctx := context.Background()
	c, _ := newTestConnector(t)
	owner, _, _ := c.NewUserIntent(ctx, OwnerMXID, "")
	room, thread := tagTestRoom(t, c, "16135550102")
	// The user pinned and unpinned the thread in mux before the network state was ever seen.
	_ = c.Store.PinThread(ctx, thread)
	_ = c.Store.UnpinThread(ctx, thread)
	_ = c.Store.ArchiveThread(ctx, thread)
	_ = c.Store.UnarchiveThread(ctx, thread)
	_ = owner.TagRoom(ctx, room, event.RoomTagFavourite, true)
	if isPinned(t, c, thread) {
		t.Fatal("first network pin overrode the user's earlier unpin")
	}
	room2, thread2 := tagTestRoom(t, c, "16135550103")
	_ = c.Store.ArchiveThread(ctx, thread2)
	_ = c.Store.UnarchiveThread(ctx, thread2)
	_ = owner.TagRoom(ctx, room2, event.RoomTagLowPriority, true)
	if isArchived(t, c, thread2) {
		t.Fatal("first network archive overrode the user's earlier unarchive")
	}
}

func mustConv(t *testing.T, c *Connector, room id.RoomID) int64 {
	t.Helper()
	convID, _, err := c.Store.ConversationIDByNativeID(context.Background(), string(room))
	if err != nil || convID == 0 {
		t.Fatalf("no conversation: %v", err)
	}
	return convID
}

// Signal resends its whole chat state on every storage sync: only changes act.
func TestSnapshotMuteAndUnreadApplyOnlyChanges(t *testing.T) {
	ctx := context.Background()
	c, _ := newTestConnector(t)
	c.Network = "signal"
	owner, _, _ := c.NewUserIntent(ctx, OwnerMXID, "")
	room, _ := tagTestRoom(t, c, "16135550104")
	convID := mustConv(t, c, room)
	conv := func() *store.Conversation {
		cv, err := c.Store.GetConversation(ctx, convID)
		if err != nil {
			t.Fatal(err)
		}
		return cv
	}
	// The user mutes in mux; the first sync saying "not muted" leaves it.
	_ = c.Store.SetConversationMuted(ctx, convID, true)
	_ = owner.MuteRoom(ctx, room, time.Time{})
	if !conv().Muted {
		t.Fatal("first unmuted snapshot undid the user's mute")
	}
	// Muting on the network applies; the user unmutes in mux; the repeated snapshot keeps it unmuted.
	_ = owner.MuteRoom(ctx, room, time.Now().Add(time.Hour))
	if !conv().Muted {
		t.Fatal("network mute not applied")
	}
	_ = c.Store.SetConversationMuted(ctx, convID, false)
	_ = owner.MuteRoom(ctx, room, time.Now().Add(time.Hour))
	if conv().Muted {
		t.Fatal("repeated mute snapshot overrode the user's unmute")
	}
	// Marked unread on the network applies once; reading in mux sticks across repeats.
	_ = owner.MarkUnread(ctx, room, true)
	if conv().UnreadCount == 0 {
		t.Fatal("network marked-unread not applied")
	}
	_ = c.Store.SetConversationUnread(ctx, convID, false)
	_ = owner.MarkUnread(ctx, room, true)
	if conv().UnreadCount != 0 {
		t.Fatal("repeated unread snapshot re-marked the chat")
	}
}
