package api

import (
	"errors"
	"testing"

	"go.mau.fi/mautrix-discord/pkg/discordid"
	telegramid "go.mau.fi/mautrix-telegram/pkg/connector/ids"
	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/localmx"
	"most/core/store"
)

func TestAnalyzerOwnershipTelegramSourceNeedsExactReceivingPortal(t *testing.T) {
	key := networkid.PortalKey{ID: telegramid.MakePortalID(telegramid.PeerTypeUser, 80002), Receiver: "80001"}
	room := localmx.RoomIDFor("telegram", key)
	native := localmx.DeterministicEventID(room, key, "42", "")
	cv := store.Conversation{ID: 1, Kind: "dm", Network: "telegram", AccountID: "telegram:80001", NativeID: string(room)}
	item := store.Item{ID: 7, ConversationID: cv.ID, Kind: "message", AccountID: cv.AccountID, NativeID: string(native)}
	if got := verifiedAnalyzerOwnerSource(&cv, &item); got != string(native) {
		t.Fatal("exact authenticated Telegram route did not retain stable event identity")
	}
	cv.ID, item.ID, item.ConversationID = 105, 544, 105
	if got := verifiedAnalyzerOwnerSource(&cv, &item); got != string(native) {
		t.Fatal("same provider event differed under another local item or conversation row ID")
	}
	item.AccountID, cv.AccountID = "telegram:88888", "telegram:88888"
	if got := verifiedAnalyzerOwnerSource(&cv, &item); got != "" {
		t.Fatal("another authenticated account inherited the route proof")
	}
	item.AccountID, cv.AccountID = "telegram:80001", "telegram:80001"
	item.NativeID = string(localmx.RandomEventID())
	if got := verifiedAnalyzerOwnerSource(&cv, &item); got != "" {
		t.Fatal("unmapped local event acquired shared authority")
	}
	item.NativeID = string(native)
	key.ID = "malformed"
	cv.NativeID = string(localmx.RoomIDFor("telegram", key))
	if got := verifiedAnalyzerOwnerSource(&cv, &item); got != "" {
		t.Fatal("malformed provider portal acquired shared authority")
	}
	key.ID = "user:80002:extra"
	cv.NativeID = string(localmx.RoomIDFor("telegram", key))
	if got := verifiedAnalyzerOwnerSource(&cv, &item); got != "" {
		t.Fatal("noncanonical provider portal acquired shared authority")
	}
}

func TestAnalyzerOwnershipDiscordSourceNeedsExactReceivingDirectPortal(t *testing.T) {
	login := discordid.MakeUserLoginID("900000000000000001")
	key := discordid.MakeChannelPortalKey("900000000000000002", login, true)
	room := localmx.RoomIDFor("discord", key)
	message := discordid.MakeMessageID("900000000000000003")
	native := localmx.DeterministicEventID(room, key, message, "")
	account := localmx.AccountID("discord", login)
	cv := store.Conversation{ID: 1, Kind: "dm", Network: "discord", AccountID: account, NativeID: string(room)}
	item := store.Item{ID: 7, ConversationID: cv.ID, Kind: "message", AccountID: account, NativeID: string(native)}
	if source := verifiedAnalyzerOwnerSource(&cv, &item); source != string(native) {
		t.Fatal("verified Discord direct route was not recognized")
	}
	cv.ID, item.ID, item.ConversationID = 105, 544, 105
	if source := verifiedAnalyzerOwnerSource(&cv, &item); source != string(native) {
		t.Fatal("same Discord event differed under another local item or conversation row ID")
	}
	next := item
	next.NativeID = string(localmx.DeterministicEventID(room, key, discordid.MakeMessageID("900000000000000004"), ""))
	if source := verifiedAnalyzerOwnerSource(&cv, &next); source == "" || source == string(native) {
		t.Fatal("two separate Discord messages did not have distinct verified identity")
	}
	for _, tt := range []struct {
		name   string
		change func(*store.Conversation, *store.Item)
	}{
		{"split room for another login", func(cv *store.Conversation, _ *store.Item) {
			wrong := discordid.MakeChannelPortalKey(string(key.ID), discordid.MakeUserLoginID("900000000000000006"), true)
			cv.NativeID = string(localmx.RoomIDFor("discord", wrong))
		}},
		{"receiverless room", func(cv *store.Conversation, _ *store.Item) {
			cv.NativeID = string(localmx.RoomIDFor("discord", discordid.MakeChannelPortalKey(string(key.ID), login, false)))
		}},
		{"noncanonical channel", func(cv *store.Conversation, _ *store.Item) {
			cv.NativeID = string(localmx.RoomIDFor("discord", discordid.MakeChannelPortalKey("0900000000000000002", login, true)))
		}},
		{"noncanonical room encoding", func(cv *store.Conversation, _ *store.Item) {
			const prefix = "!discord."
			cv.NativeID = prefix + "\n" + cv.NativeID[len(prefix):]
		}},
		{"noncanonical event digest", func(_ *store.Conversation, item *store.Item) {
			item.NativeID = "$\r\n" + item.NativeID[1:]
		}},
		{"guild or group room", func(cv *store.Conversation, _ *store.Item) { cv.Kind = "group" }},
		{"noncanonical login", func(cv *store.Conversation, item *store.Item) {
			bad := discordid.MakeUserLoginID("+900000000000000001")
			cv.AccountID = localmx.AccountID("discord", bad)
			item.AccountID = cv.AccountID
			cv.NativeID = string(localmx.RoomIDFor("discord", discordid.MakeChannelPortalKey(string(key.ID), bad, true)))
		}},
		{"unaccepted message request", func(cv *store.Conversation, _ *store.Item) { cv.Request = true }},
		{"archive projection", func(cv *store.Conversation, _ *store.Item) { cv.ArchiveReadOnly = true }},
		{"outgoing message", func(_ *store.Conversation, item *store.Item) { item.FromMe = true }},
		{"unmapped event", func(_ *store.Conversation, item *store.Item) { item.NativeID = string(localmx.RandomEventID()) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			changed, event := cv, item
			tt.change(&changed, &event)
			if verifiedAnalyzerOwnerSource(&changed, &event) != "" {
				t.Fatal("unproven route gained shared Analyzer authority")
			}
		})
	}
}

func TestAnalyzerOwnershipInitialEnrollmentWaitsForAnyProfileAndPhysicalJoin(t *testing.T) {
	c := &Core{}
	c.analyzerWorking.Store(&analyzerOpportunity{profile: "fictional-private-profile"})
	if err := c.stageAnalyzerOwner(t.Context(), store.AnalyzerOwnerBinding{}, false); !errors.Is(err, errAnalyzerOwnerDraining) {
		t.Fatal("initial enrollment did not wait for a different-profile Analyzer opportunity")
	}
	c.analyzerWorking.Store(nil)
	c.nativeAnalyzer.SetQuiescing(true)
	if err := c.stageAnalyzerOwner(t.Context(), store.AnalyzerOwnerBinding{}, false); !errors.Is(err, errAnalyzerOwnerDraining) {
		t.Fatal("empty native ticket was mistaken for a joined physical worker")
	}
}
