//go:build !no_signal

package networks

import (
	signal "go.mau.fi/mautrix-signal/pkg/connector"
	"maunium.net/go/mautrix/bridgev2"
)

// SignalQRInstructions replaces the connector's text on its QR step (chat-networks.md "Signal").
const SignalQRInstructions = "On your phone, open Signal, go to Settings → Linked devices → Link a new device, and scan this code."

func init() {
	register(&Network{ID: "signal", DisplayName: "Signal", New: newSignal, Reset: resetSignal,
		// Only the linked-device QR login: most is a secondary device, like Signal Desktop. Any
		// flow upstream may add, such as registering most as the primary device, which would move
		// the user's number off their phone, stays hidden and is refused (safety.md).
		LoginFlows:      []string{"qr"},
		FlowLabels:      map[string]bridgev2.LoginFlow{"qr": {Name: "Link as a device", Description: "Scan a QR code with Signal on your phone (Settings → Linked devices)"}},
		Recommended:     "qr",
		RecommendReason: "Your number stays on your phone",
		AdjustLoginStep: adjustSignalStep,
	})
}

func newSignal(s *Settings) (bridgev2.NetworkConnector, error) {
	connector := &signal.SignalConnector{}
	cfg, err := loadDefaults[signal.SignalConfig](connector)
	if err != nil {
		return nil, err
	}
	// Signal > Settings > Linked devices shows this name. Existing links keep the name they were
	// created with.
	cfg.DeviceName = deviceName(s)
	// The phone's own contact names first, as for WhatsApp, then the Signal profile.
	cfg.DisplaynameTemplate = `{{or .ContactName .ProfileName .PhoneNumber .Username "Unknown user"}}`
	cfg.UseContactAvatars = true
	cfg.NumberInTopic = false
	cfg.NoteToSelfAvatar = ""
	cfg.ExtEvPolls = false
	if err = cfg.PostProcess(); err != nil {
		return nil, err
	}
	return connector, nil
}

func adjustSignalStep(step *bridgev2.LoginStep) {
	if step.StepID == signal.LoginStepQR {
		step.Instructions = SignalQRInstructions
	}
}

// resetSignal makes signalmeow drop its websockets and reconnect on its own.
func resetSignal(login *bridgev2.UserLogin) bool {
	sc, ok := login.Client.(*signal.SignalClient)
	if !ok || sc.Client == nil || !sc.Client.IsLoggedIn() || sc.Client.AuthedWS == nil {
		return false
	}
	sc.Client.ForceReconnect()
	return true
}
