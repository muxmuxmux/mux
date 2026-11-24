//go:build !no_whatsapp

package networks

import (
	"encoding/json"
	"testing"

	whatsapp "go.mau.fi/mautrix-whatsapp/pkg/connector"

	"most/core/localmx"
	"most/core/store"
)

// TestWhatsAppPlaceholderNotice pins localmx's reading of the pinned connector's placeholder: its
// notice text maps to a pending item (chat-networks.md "WhatsApp messages waiting for decryption").
func TestWhatsAppPlaceholderNotice(t *testing.T) {
	content, _ := json.Marshal(map[string]any{
		"msgtype": "m.notice", "body": whatsapp.UndecryptableMessageNotice, "fi.mau.whatsapp.undecryptable": true,
	})
	m, ok := localmx.MapEvent("m.room.message", content, "")
	if !ok || m.Kind != store.KindPending || m.Summary != localmx.PendingSummary {
		t.Fatalf("placeholder maps to %+v, %v", m, ok)
	}
}
