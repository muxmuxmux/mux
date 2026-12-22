//go:build !no_discord

package api

import (
	"testing"

	"github.com/bwmarrin/discordgo"
	discord "go.mau.fi/mautrix-discord/pkg/connector"
	"go.mau.fi/mautrix-discord/pkg/discordid"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/localmx"
	"most/core/store"
)

func TestAnalyzerOwnershipDiscordRequiresCurrentAuthenticatedPrincipal(t *testing.T) {
	const principal = "900000000000000001"
	for _, tt := range []struct {
		name, self, bridge, token string
		want                      bool
	}{
		{"matching session", principal, "discord", "synthetic-token", true},
		{"different session", "900000000000000002", "discord", "synthetic-token", false},
		{"no session identity", "", "discord", "synthetic-token", false},
		{"different bridge", principal, "telegram", "synthetic-token", false},
		{"logged out", principal, "discord", "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			state := discordgo.NewState()
			if tt.self != "" {
				state.User = &discordgo.User{ID: tt.self}
			}
			login := &bridgev2.UserLogin{UserLogin: &database.UserLogin{
				BridgeID: networkid.BridgeID(tt.bridge), UserMXID: localmx.OwnerMXID,
				ID: discordid.MakeUserLoginID(principal), Metadata: &discordid.UserLoginMetadata{Token: tt.token},
			}}
			login.Client = &discord.DiscordClient{UserLogin: login, Session: &discordgo.Session{State: state}}
			account := &store.Account{Network: "discord", LoginID: principal}
			if got := analyzerOwnerAuthenticatedLogin(account, login); got != tt.want {
				t.Fatalf("eligible = %v, want %v", got, tt.want)
			}
		})
	}
}
