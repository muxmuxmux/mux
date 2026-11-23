//go:build !no_whatsapp

package networks

import (
	"context"
	"time"

	whatsapp "go.mau.fi/mautrix-whatsapp/pkg/connector"
	"go.mau.fi/whatsmeow/types/events"
	"maunium.net/go/mautrix/bridgev2"
)

func init() {
	register(&Network{ID: "whatsapp", DisplayName: "WhatsApp", New: newWhatsApp, Wake: wakeWhatsApp, Reset: resetWhatsApp,
		Recommended: "qr", RecommendReason: "Most reliable"})
}

func newWhatsApp(s *Settings) (bridgev2.NetworkConnector, error) {
	connector := &whatsapp.WhatsAppConnector{}
	cfg, err := loadDefaults[whatsapp.Config](connector)
	if err != nil {
		return nil, err
	}
	// WhatsApp > Linked devices shows this name. Existing links keep the name they were created with.
	cfg.OSName = deviceName(s)
	cfg.BrowserName = "chrome"
	cfg.DisplaynameTemplate = `{{or .FullName .BusinessName .PushName .Phone .RedactedPhone "Unknown user"}}`
	cfg.ExtEvPolls = false
	cfg.URLPreviews = false
	cfg.CallStartNotices = true
	cfg.InitialAutoReconnect = true
	cfg.UseWhatsAppRetryStore = true
	cfg.AnimatedSticker.Target = "disable"
	// Careful history: only what WhatsApp sends at pairing, no full sync request.
	cfg.HistorySync.RequestFullSync = false
	cfg.HistorySync.MaxInitialConversations = 50
	cfg.HistorySync.DispatchWait = 5 * time.Second
	cfg.HistorySync.MediaRequests.AutoRequestMedia = false
	if err = cfg.PostProcess(); err != nil {
		return nil, err
	}
	return &waConnector{connector}, nil
}

// waConnector adds most's own whatsmeow event handler to each login, for the call signals the
// connector ignores (CallAccept, CallReject, CallTerminate). Every other method is the connector's.
type waConnector struct {
	*whatsapp.WhatsAppConnector
}

func (wa *waConnector) LoadUserLogin(ctx context.Context, login *bridgev2.UserLogin) error {
	if err := wa.WhatsAppConnector.LoadUserLogin(ctx, login); err != nil {
		return err
	}
	if wc, ok := login.Client.(*whatsapp.WhatsAppClient); ok && wc.Client != nil {
		wc.Client.AddEventHandler(func(evt any) {
			e := CallEvent{Network: "whatsapp", Login: login}
			switch v := evt.(type) {
			case *events.CallAccept:
				e.Kind, e.CallID, e.TS = "accept", v.CallID, v.Timestamp
			case *events.CallReject:
				e.Kind, e.CallID, e.TS = "reject", v.CallID, v.Timestamp
			case *events.CallTerminate:
				e.Kind, e.CallID, e.Reason, e.TS = "terminate", v.CallID, v.Reason, v.Timestamp
			default:
				return
			}
			emitCall(e)
		})
	}
	return nil
}

func deviceName(s *Settings) string {
	if s != nil && s.DeviceName != "" {
		return s.DeviceName
	}
	return "most"
}

func resetWhatsApp(login *bridgev2.UserLogin) bool {
	wc, ok := login.Client.(*whatsapp.WhatsAppClient)
	return ok && resetWhatsmeow(wc.Client)
}

func wakeWhatsApp(ctx context.Context, login *bridgev2.UserLogin) WakeResult {
	wc, ok := login.Client.(*whatsapp.WhatsAppClient)
	if !ok {
		return WakeResult{}
	}
	return wakeWhatsmeow(ctx, wc.Client)
}
