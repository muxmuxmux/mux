//go:build !no_messenger

package networks

import (
	"context"

	meta "go.mau.fi/mautrix-meta/pkg/connector"
	"maunium.net/go/mautrix/bridgev2"
)

func init() {
	register(&Network{ID: "messenger", DisplayName: "Messenger", New: newMessenger, Wake: wakeMessenger, Reset: resetMessenger,
		Recommended: "messenger", RecommendReason: "Least likely to be flagged"})
}

func newMessenger(s *Settings) (bridgev2.NetworkConnector, error) {
	connector := &meta.MetaConnector{}
	cfg, err := loadDefaults[meta.Config](connector)
	if err != nil {
		return nil, err
	}
	if err = cfg.PostProcess(); err != nil {
		return nil, err
	}
	return &messengerConnector{MetaConnector: connector}, nil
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
