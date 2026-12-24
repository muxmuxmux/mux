package api

import (
	"encoding/base64"
	"strconv"
	"strings"

	telegramid "go.mau.fi/mautrix-telegram/pkg/connector/ids"
	"maunium.net/go/mautrix/id"

	"most/core/localmx"
	"most/core/store"
)

func verifiedAnalyzerOwnerSource(cv *store.Conversation, item *store.Item) string {
	if cv == nil || item == nil || cv.Kind != "dm" || cv.ArchiveReadOnly || cv.Request || item.Kind != "message" ||
		!analyzerInbound(item) || cv.AccountID != item.AccountID || cv.ID != item.ConversationID {
		return ""
	}
	bridge, key, ok := localmx.ParseRoomID(id.RoomID(cv.NativeID))
	if !ok || bridge != cv.Network || key.Receiver == "" || localmx.LoginOfAccount(bridge, cv.AccountID) != key.Receiver {
		return ""
	}
	switch bridge {
	case "telegram":
		_, rawUser, ok := strings.Cut(string(key.ID), ":")
		user, err := strconv.ParseInt(rawUser, 10, 64)
		if !ok || err != nil || user <= 0 || telegramid.MakePortalID(telegramid.PeerTypeUser, user) != key.ID {
			return ""
		}
	case "discord":
		// The connector maps ChannelTypeDM to a DM room and always uses the login
		// as its receiver. The channel and login IDs are provider snowflakes.
		if string(localmx.RoomIDFor(bridge, key)) != cv.NativeID ||
			!analyzerDiscordSnowflake(string(key.ID)) || !analyzerDiscordSnowflake(string(key.Receiver)) {
			return ""
		}
	default:
		return ""
	}
	// localmx generates a 32-byte digest from the provider message and its part for this
	// exact room and receiver. Unmapped local events use a separate 24-byte random ID.
	if !strings.HasPrefix(item.NativeID, "$") || !strings.HasSuffix(item.NativeID, ":"+localmx.ServerName) {
		return ""
	}
	wire := strings.TrimSuffix(item.NativeID[1:], ":"+localmx.ServerName)
	raw, err := base64.RawURLEncoding.Strict().DecodeString(wire)
	if err != nil || len(raw) != 32 {
		return ""
	}
	if bridge == "discord" && base64.RawURLEncoding.EncodeToString(raw) != wire {
		return ""
	}
	return item.NativeID
}

func analyzerDiscordSnowflake(value string) bool {
	id, err := strconv.ParseUint(value, 10, 64)
	return err == nil && id > 0 && strconv.FormatUint(id, 10) == value
}
