//go:build no_discord

package api

import "maunium.net/go/mautrix/bridgev2"

func analyzerOwnerDiscordPrincipalMatches(*bridgev2.UserLogin) bool { return false }
