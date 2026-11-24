//go:build !no_xmpp

package networks

import (
	"time"

	xmpp "github.com/keplersj/mautrix-xmpp/pkg/connector"
	"maunium.net/go/mautrix/bridgev2"
)

// XMPP runs through keplersj/mautrix-xmpp, a bridgev2 connector on mellium.im/xmpp, used unmodified
// (xmpp.md "XMPP").
const (
	// XMPPResourcePrefix names the resource most binds, so the user's other clients see "most.<id>".
	XMPPResourcePrefix = "most"
	// XMPPPingInterval is how often the connector pings the server. Stream management acks and the
	// MAM catch-up after a reconnect cover what a dead connection missed, so a phone pings rarely.
	XMPPPingInterval = 4 * time.Minute
	// XMPPLoginHint is added to the connector's login step (xmpp.md "Login").
	XMPPLoginHint = "most connects as one more client of your account, over TLS. Messages are not end-to-end encrypted in most: OMEMO chats show a notice to read them in your XMPP app."
)

func init() {
	register(&Network{
		ID:              "xmpp",
		DisplayName:     "XMPP",
		New:             newXMPP,
		Recommended:     "password",
		RecommendReason: "The only method; your JID and password",
		FlowLabels: map[string]bridgev2.LoginFlow{"password": {
			Name:        "JID and password",
			Description: "Sign in to your XMPP (Jabber) account, like user@example.org",
		}},
		AdjustLoginStep: adjustXMPPStep,
	})
}

// XMPPCredentialsStep is the connector's JID-and-password step.
const XMPPCredentialsStep = "fi.mau.xmpp.login.credentials"

// adjustXMPPStep replaces the connector's instructions, which speak of "the bridge", with most's.
func adjustXMPPStep(step *bridgev2.LoginStep) {
	if step.Type != bridgev2.LoginStepTypeUserInput || step.StepID != XMPPCredentialsStep {
		return
	}
	step.Instructions = "Enter your XMPP address and password. " + XMPPLoginHint
}

func newXMPP(s *Settings) (bridgev2.NetworkConnector, error) {
	connector := &xmpp.XMPPConnector{Version: "most"}
	cfg, err := loadDefaults[xmpp.Config](connector)
	if err != nil {
		return nil, err
	}
	cfg.ResourcePrefix = XMPPResourcePrefix
	cfg.PingInterval = xmpp.Duration(XMPPPingInterval)
	// No metrics listener on the phone; no message content in the log (safety.md).
	cfg.Metrics.Enabled = false
	cfg.Metrics.Pprof = false
	cfg.LogMessageContent = false
	// Markers and typing go out only when localmx hands them over, which follows the receipt
	// policy (chat-networks.md "Incognito").
	cfg.SendReadMarkers = true
	cfg.SendTyping = true
	if err = cfg.Validate(); err != nil {
		return nil, err
	}
	return connector, nil
}
