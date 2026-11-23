//go:build !no_telegram

package networks

import (
	"fmt"

	telegram "go.mau.fi/mautrix-telegram/pkg/connector"
	"maunium.net/go/mautrix/bridgev2"
)

func init() {
	register(&Network{ID: "telegram", DisplayName: "Telegram", New: newTelegram, NeedsConfig: telegramNeeds})
}

// Telegram keepalive (chat-networks.md): disconnect_delay is their sum, 300 s.
const (
	TelegramPingInterval = 270
	TelegramPingTimeout  = 30
)

func telegramNeeds(s *Settings) string {
	if s == nil || s.Telegram.APIID == 0 || s.Telegram.APIHash == "" {
		return "telegram_api_keys"
	}
	return ""
}

func newTelegram(s *Settings) (bridgev2.NetworkConnector, error) {
	if telegramNeeds(s) != "" {
		return nil, fmt.Errorf("telegram needs your own api_id and api_hash from my.telegram.org")
	}
	connector := &telegram.TelegramConnector{}
	tg, err := loadDefaults[telegram.TelegramConfig](connector)
	if err != nil {
		return nil, err
	}
	tg.APIID, tg.APIHash = s.Telegram.APIID, s.Telegram.APIHash
	// gotd sends ping_delay_disconnect with disconnect_delay = interval + timeout, and Telegram closes
	// the socket that long after the last ping. While the phone's CPU sleeps, gotd's ping timer does
	// not run, so the default 30 s + 10 s dropped the connection 40 s into every sleep. A 5-minute
	// delay keeps an idle connection through ordinary sleeps (chat-networks.md, "Telegram keepalive").
	tg.Ping.IntervalSeconds, tg.Ping.TimeoutSeconds = TelegramPingInterval, TelegramPingTimeout
	// Telegram > Settings > Devices shows this name.
	tg.DeviceInfo.DeviceModel = deviceName(s)
	tg.Sync.UpdateLimit, tg.Sync.CreateLimit = 100, 100
	tg.Sync.DirectChats = true
	tg.MemberList.MaxInitialSync = 20
	tg.ContactNames, tg.ContactAvatars = true, true
	tg.AnimatedSticker.Target = "disable"
	tg.AlwaysTombstoneOnSupergroupMigration = true
	tg.SavedMessagesAvatar = ""
	if err = tg.PostProcess(); err != nil {
		return nil, err
	}
	if err = connector.ValidateConfig(); err != nil {
		return nil, err
	}
	return connector, nil
}
