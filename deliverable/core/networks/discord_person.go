//go:build !no_discord

package networks

import (
	"context"
	"errors"

	"github.com/bwmarrin/discordgo"
	"go.mau.fi/mautrix-discord/pkg/connector"
	"go.mau.fi/mautrix-discord/pkg/discordid"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"
)

// Discord's connector has no delete-chat handler and no unfriend call, but exports its session, so
// mux makes the web client's own calls through it (people.md "On the network").
func init() {
	directDM["discord"] = discordCloseDM
	directRemover["discord"] = discordRemoveFriend
}

func discordLoginSession(login *bridgev2.UserLogin) (*discordgo.Session, error) {
	dc, ok := login.Client.(*connector.DiscordClient)
	if !ok || dc.Session == nil || !dc.IsLoggedIn() {
		return nil, bridgev2.ErrNotLoggedIn
	}
	return dc.Session, nil
}

// discordCloseDM closes a 1:1 DM (DELETE /channels/{id}). It refuses anything the state cache does
// not know as a DM, so a guild channel or a group DM is never deleted or left.
func discordCloseDM(_ context.Context, login *bridgev2.UserLogin, portal networkid.PortalKey) error {
	s, err := discordLoginSession(login)
	if err != nil {
		return err
	}
	chID := discordid.ParseChannelPortalID(portal.ID)
	ch, err := s.State.Channel(chID)
	if err != nil || ch == nil || ch.Type != discordgo.ChannelTypeDM {
		return errors.New("only a Discord DM can be closed from mux")
	}
	_, err = s.ChannelDelete(chID)
	return err
}

// discordRemoveFriend removes a friend (RelationshipDelete).
func discordRemoveFriend(_ context.Context, login *bridgev2.UserLogin, userID networkid.UserID) error {
	s, err := discordLoginSession(login)
	if err != nil {
		return err
	}
	return s.RelationshipDelete(discordid.ParseUserID(userID))
}
