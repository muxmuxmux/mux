//go:build !no_discord

package api

import (
	discord "go.mau.fi/mautrix-discord/pkg/connector"
	"maunium.net/go/mautrix/bridgev2"
)

func analyzerOwnerDiscordPrincipalMatches(login *bridgev2.UserLogin) bool {
	client, ok := login.Client.(*discord.DiscordClient)
	// IsLoggedIn reads connector health, so check it outside the session state lock.
	if !ok || client == nil || client.UserLogin != login || !client.IsLoggedIn() {
		return false
	}
	session := client.Session
	if session == nil || session.State == nil {
		return false
	}
	state := session.State
	state.RLock()
	defer state.RUnlock()
	return state.User != nil && state.User.ID == string(login.ID)
}
