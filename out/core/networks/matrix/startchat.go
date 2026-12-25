//go:build goolm

package matrix

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

var _ bridgev2.IdentifierResolvingNetworkAPI = (*MatrixClient)(nil)

// ResolveIdentifier resolves a Matrix user ID. With createChat it opens the direct chat with that
// user: the account's existing m.direct room with them, or a new encrypted direct room that
// invites them and joins m.direct (matrix.md "Messages", people.md "Connect and add"). The core
// calls it only for the user's tap on Start chat or their first send.
func (c *MatrixClient) ResolveIdentifier(ctx context.Context, identifier string, createChat bool) (*bridgev2.ResolveIdentifierResponse, error) {
	user := id.UserID(identifier)
	if _, _, err := user.Parse(); err != nil {
		return nil, fmt.Errorf("not a Matrix user ID: %w", err)
	}
	if user == c.ownID() {
		return nil, errors.New("you can't start a chat with yourself")
	}
	resp := &bridgev2.ResolveIdentifierResponse{UserID: GhostID(user), UserInfo: c.userInfo(user, "", "")}
	if !createChat {
		return resp, nil
	}
	if room := c.directWith(ctx, user); room != "" {
		resp.Chat = &bridgev2.CreateChatResponse{PortalKey: c.portalKey(room)}
		return resp, nil
	}
	if err := c.ensureCrypto(ctx); err != nil {
		return nil, err
	}
	encryption := &event.EncryptionEventContent{Algorithm: id.AlgorithmMegolmV1}
	created, err := c.cli.CreateRoom(ctx, &mautrix.ReqCreateRoom{
		Preset:   "trusted_private_chat",
		IsDirect: true,
		Invite:   []id.UserID{user},
		InitialState: []*event.Event{{
			Type:    event.StateEncryption,
			Content: event.Content{Parsed: encryption},
		}},
	})
	if err != nil {
		return nil, fmt.Errorf("create the chat: %w", err)
	}
	c.cryptoMu.Lock()
	err = c.cli.StateStore.SetEncryptionEvent(ctx, created.RoomID, encryption)
	c.cryptoMu.Unlock()
	if directErr := c.addDirect(ctx, user, created.RoomID); directErr != nil {
		// The room exists and the person is invited; other clients just won't list it as direct.
		c.log.Warn().Err(directErr).Msg("Couldn't record the new chat in m.direct")
	}
	if err != nil {
		return nil, fmt.Errorf("save the new chat's encryption state: %w", err)
	}
	resp.Chat = &bridgev2.CreateChatResponse{PortalKey: c.portalKey(created.RoomID)}
	return resp, nil
}

// directWith returns the account's m.direct room with user, if any. m.direct also keeps rooms the
// account has left, where nothing can be sent, so the homeserver says which ones it is in. Without
// that answer, or with an invitation still open, a listed room is used, never a second one created.
func (c *MatrixClient) directWith(ctx context.Context, user id.UserID) id.RoomID {
	c.mu.Lock()
	var rooms []id.RoomID
	var invited id.RoomID
	for room, with := range c.meta().Direct {
		if with == user {
			rooms = append(rooms, room)
			if c.meta().Invites[room] != nil {
				invited = room
			}
		}
	}
	c.mu.Unlock()
	if len(rooms) == 0 {
		return ""
	}
	slices.Sort(rooms)
	joined, err := c.cli.JoinedRooms(ctx)
	if err != nil {
		c.log.Warn().Err(err).Msg("Couldn't check which direct chats the account is still in")
		return rooms[0]
	}
	for _, room := range rooms {
		if slices.Contains(joined.JoinedRooms, room) {
			return room
		}
	}
	return invited
}

// addDirect adds the room to the account's m.direct for user, keeping every other entry.
func (c *MatrixClient) addDirect(ctx context.Context, user id.UserID, room id.RoomID) error {
	direct := event.DirectChatsEventContent{}
	if err := c.cli.GetAccountData(ctx, event.AccountDataDirectChats.Type, &direct); err != nil && !errors.Is(err, mautrix.MNotFound) {
		return err
	}
	direct[user] = append(direct[user], room)
	if err := c.cli.SetAccountData(ctx, event.AccountDataDirectChats.Type, &direct); err != nil {
		return err
	}
	c.mu.Lock()
	if c.meta().Direct == nil {
		c.meta().Direct = map[id.RoomID]id.UserID{}
	}
	c.meta().Direct[room] = user
	c.mu.Unlock()
	return nil
}
