//go:build !no_telegram

package api

import (
	telegram "go.mau.fi/mautrix-telegram/pkg/connector"
	"maunium.net/go/mautrix/bridgev2"
)

func telegramExpiryLogin(login *bridgev2.UserLogin) bool {
	metadata, ok := login.Metadata.(*telegram.UserLoginMetadata)
	return ok && metadata != nil && !metadata.IsBot
}
