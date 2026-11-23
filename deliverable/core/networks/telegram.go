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
