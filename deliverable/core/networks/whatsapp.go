//go:build !no_whatsapp

package networks

import (
	"context"
	"time"

	whatsapp "go.mau.fi/mautrix-whatsapp/pkg/connector"
	"maunium.net/go/mautrix/bridgev2"
)

func init() {
	register(&Network{ID: "whatsapp", DisplayName: "WhatsApp", New: newWhatsApp, Wake: wakeWhatsApp})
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
	return connector, nil
}

func deviceName(s *Settings) string {
	if s != nil && s.DeviceName != "" {
		return s.DeviceName
	}
	return "most"
}

func wakeWhatsApp(ctx context.Context, client bridgev2.NetworkAPI) WakeResult {
	wc, ok := client.(*whatsapp.WhatsAppClient)
	if !ok {
		return WakeResult{}
	}
	return wakeWhatsmeow(ctx, wc.Client)
}
