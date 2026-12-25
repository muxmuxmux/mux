//go:build goolm

package matrix

import (
	"context"
	"strings"
	"time"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"most/core/localmx"
)

// A public room's full state is megabytes, and people join and leave it all day. In a named group
// with more members than exact group matching accepts, a member change alters nothing but that
// member, so it is applied from the event itself (matrix.md "Conversations").

// bigRoomSize is the most member events a group's state may hold for its full state to be read at each
// change; bigRoomFor is how long a larger one goes without a full read. bigRoomSize varies in tests.
var bigRoomSize = localmx.GroupRosterProofLimit + 1

const bigRoomFor = 24 * time.Hour

// noteBig records a full state read of a large named group; any other room is read at each change.
func (c *MatrixClient) noteBig(roomID id.RoomID, state mautrix.RoomStateMap, info *bridgev2.ChatInfo) {
	named := false
	if evt := state[event.StateRoomName][""]; evt != nil {
		parse(evt)
		named = strings.TrimSpace(evt.Content.AsRoomName().Name) != ""
	}
	c.membersMu.Lock()
	defer c.membersMu.Unlock()
	if named && info.Type != nil && *info.Type == database.RoomTypeDefault && len(state[event.StateMember]) > bigRoomSize {
		c.big[roomID] = time.Now()
	} else {
		delete(c.big, roomID)
	}
}

// forgetBig makes the room's next change read its full state.
func (c *MatrixClient) forgetBig(roomID id.RoomID) {
	c.membersMu.Lock()
	defer c.membersMu.Unlock()
	delete(c.big, roomID)
}

// memberChangeInfo is GetChatInfo for a sync that changed only these members: for a large group just
// them, for any other room its full state.
func (c *MatrixClient) memberChangeInfo(roomID id.RoomID, evts []*event.Event) func(context.Context, *bridgev2.Portal) (*bridgev2.ChatInfo, error) {
	return func(ctx context.Context, portal *bridgev2.Portal) (*bridgev2.ChatInfo, error) {
		c.membersMu.Lock()
		read, big := c.big[roomID]
		c.membersMu.Unlock()
		c.mu.Lock()
		_, direct := c.meta().Direct[roomID]
		c.mu.Unlock()
		if !big || direct || portal.MXID == "" || time.Since(read) > bigRoomFor {
			return c.GetChatInfo(ctx, portal)
		}
		members := bridgev2.ChatMemberMap{}
		for _, evt := range evts {
			m, ok := evt.Content.Parsed.(*event.MemberEventContent)
			if !ok || m == nil {
				return c.GetChatInfo(ctx, portal)
			}
			userID := id.UserID(*evt.StateKey)
			change := bridgev2.ChatMember{EventSender: c.sender(userID), Membership: event.MembershipLeave}
			if m.Membership == event.MembershipJoin || m.Membership == event.MembershipInvite {
				change.Membership, change.UserInfo = m.Membership, c.userInfo(userID, m.Displayname, m.AvatarURL)
			}
			members.Set(change)
		}
		return &bridgev2.ChatInfo{Members: &bridgev2.ChatMemberList{MemberMap: members}, CanBackfill: true}, nil
	}
}
