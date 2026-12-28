//go:build no_telegram

package api

import "maunium.net/go/mautrix/bridgev2"

func telegramExpiryLogin(*bridgev2.UserLogin) bool { return false }
