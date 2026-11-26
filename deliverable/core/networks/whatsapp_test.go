//go:build !no_whatsapp

package networks

import (
	"encoding/json"
	"testing"
	"time"

	whatsapp "go.mau.fi/mautrix-whatsapp/pkg/connector"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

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

func TestWhatsAppProfileAboutFromVerifiedPersonEvent(t *testing.T) {
	ts := time.Unix(30, 0)
	status, ok := whatsAppProfileAbout(&events.UserAbout{JID: types.NewJID("700", types.HiddenUserServer), Status: "Biking", Timestamp: ts})
	if !ok || status.Network != "whatsapp" || len(status.NativeIDs) != 1 ||
		status.NativeIDs[0] != "lid-700" || status.Text != "Biking" || !status.Updated.Equal(ts) {
		t.Fatal("confirmed WhatsApp profile update lost its source")
	}
	if _, ok = whatsAppProfileAbout(&events.UserAbout{JID: types.StatusBroadcastJID, Timestamp: ts}); ok {
		t.Fatal("story broadcast was mistaken for a person's About")
	}
}
