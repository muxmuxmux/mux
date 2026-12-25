//go:build !no_messenger

package networks

import (
	"context"
	"errors"
	"strconv"
	"time"

	meta "go.mau.fi/mautrix-meta/pkg/connector"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/mautrix-meta/pkg/metaid"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
)

func init() {
	register(&Network{ID: "messenger", DisplayName: "Messenger", New: newMessenger, Wake: wakeMessenger, Reset: resetMessenger,
		Recommended: "messenger", RecommendReason: "Least likely to be flagged", MessageEncryption: messengerMessageEncryption,
		CheckExistingThread: messengerExistingThread})
}

func messengerMessageEncryption(_ context.Context, login *bridgev2.UserLogin, portal *bridgev2.Portal) bool {
	if _, ok := login.Client.(*meta.MetaClient); !ok {
		return false
	}
	metadata, ok := portal.Metadata.(*metaid.PortalMetadata)
	return ok && metadata != nil && (metadata.ThreadType == table.ENCRYPTED_OVER_WA_ONE_TO_ONE ||
		metadata.ThreadType == table.ENCRYPTED_OVER_WA_GROUP)
}

func messengerExistingThread(ctx context.Context, login *bridgev2.UserLogin, portal *bridgev2.Portal, root *database.Message) error {
	client, ok := login.Client.(*meta.MetaClient)
	if !ok || client.Main == nil || client.Main.DB == nil {
		return errors.New("The Messenger thread route is unavailable")
	}
	parsed, ok := metaid.ParseMessageID(root.ID).(metaid.ParsedFBMessageID)
	if !ok || parsed.ID == "" {
		return errors.New("The original Messenger message is unavailable")
	}
	// A missing mapping makes the connector fall through to the community's channel. Only
	// enter the send path after matching the root and the native parent of this subthread.
	subthread, err := client.Main.DB.GetThreadByMessage(ctx, parsed.ID)
	if err != nil || subthread == 0 {
		return errors.New("The Messenger thread hasn't synced its sending route yet")
	}
	parent, messageID, err := client.Main.DB.GetThreadByKey(ctx, subthread)
	expected := metaid.ParseFBPortalID(portal.ID)
	if err != nil || expected == 0 || subthread == expected || parent != expected || messageID != parsed.ID {
		return errors.New("The Messenger thread route doesn't match this chat")
	}
	return nil
}

func newMessenger(s *Settings) (bridgev2.NetworkConnector, error) {
	connector := &meta.MetaConnector{}
	cfg, err := loadDefaults[meta.Config](connector)
	if err != nil {
		return nil, err
	}
	// Encrypted history is used only once a login is enrolled in its secure storage backup, which
	// happens from account settings, never at sign-in (chat-networks.md "Messenger encrypted
	// history").
	cfg.E2EEBackfill = true
	connector.DisableLoginHistoryPIN = true
	if err = cfg.PostProcess(); err != nil {
		return nil, err
	}
	if s != nil && s.ContactPresence != nil {
		publish := s.ContactPresence
		connector.PresenceObserver = func(login *bridgev2.UserLogin, update meta.ContactPresenceUpdate) {
			publish(messengerPresenceEvent(login, update, time.Now()))
		}
	}
	connector.CustomizationObserver = newMetaCustomization("messenger", s)
	return &messengerConnector{MetaConnector: connector}, nil
}

// messengerPresenceActive is the LightSpeed contact presence status for "active now".
// [unverified] It matches the legacy Messenger presence value; check it on a live session.
const messengerPresenceActive = 2

// messengerPresenceTTL bounds a row that carries no expiry of its own.
const messengerPresenceTTL = 15 * time.Minute

func messengerPresenceEvent(login *bridgev2.UserLogin, update meta.ContactPresenceUpdate, now time.Time) ContactPresenceEvent {
	evt := ContactPresenceEvent{Network: "messenger", Login: login, Reset: update.Truncate}
	for _, c := range update.Contacts {
		p := ContactPresence{NativeID: strconv.FormatInt(c.ContactID, 10), Online: c.Status == messengerPresenceActive}
		if p.Online {
			p.Expires = now.Add(messengerPresenceTTL)
			if c.ExpirationTimestampMs > 0 {
				p.Expires = time.UnixMilli(c.ExpirationTimestampMs)
			}
		}
		evt.Contacts = append(evt.Contacts, p)
	}
	return evt
}

type messengerConnector struct{ *meta.MetaConnector }

func (c *messengerConnector) GetCapabilities() *bridgev2.NetworkGeneralCapabilities {
	return explicitReadCapabilities(c.MetaConnector.GetCapabilities())
}

// wakeMessenger checks the encrypted-chat (whatsmeow) connection; the main Messenger socket pings
// itself.
// resetMessenger reconnects only the encrypted-chat (whatsmeow) socket the keepalive checks.
func resetMessenger(login *bridgev2.UserLogin) bool {
	mc, ok := login.Client.(*meta.MetaClient)
	return ok && resetWhatsmeow(mc.E2EEClient)
}

func wakeMessenger(ctx context.Context, login *bridgev2.UserLogin) WakeResult {
	mc, ok := login.Client.(*meta.MetaClient)
	if !ok {
		return WakeResult{}
	}
	return wakeWhatsmeow(ctx, mc.E2EEClient)
}
