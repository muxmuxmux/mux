//go:build !no_whatsapp

package networks

import (
	"context"
	"testing"

	"go.mau.fi/mautrix-whatsapp/pkg/waid"
	"go.mau.fi/whatsmeow/types"
)

// TestEveryNetworkBuildsWithoutSettings builds each connector with no settings: it starts from the
// defaults, or says what it needs, as it does with empty settings.
func TestEveryNetworkBuildsWithoutSettings(t *testing.T) {
	for _, id := range IDs() {
		n, err := Get(id)
		if err != nil {
			t.Fatal(err)
		}
		connector, err := n.New(nil)
		if needs := n.NeedsConfig(&Settings{}); (err != nil) != (needs != "") {
			t.Errorf("%s without settings: %v, needs %q", id, err, needs)
		} else if err == nil && connector == nil {
			t.Errorf("%s without settings built no connector", id)
		}
	}
}

// TestStoryReceiptNeedsAPermit asks for a story receipt without a permit: nothing is sent.
func TestStoryReceiptNeedsAPermit(t *testing.T) {
	if StoryReceiptPermit(nil).granted() {
		t.Fatal("a missing permit was granted")
	}
	peer := types.NewJID("16135550101", types.DefaultUserServer)
	client := &statusReceiptClientFixture{connected: true, loggedIn: true, privacy: types.PrivacySettingAll}
	if got := sendWhatsAppStatusReceipt(context.Background(), client, func(types.JID) bool { return false },
		waid.MakeMessageID(types.StatusBroadcastJID, peer, "fixture-post"), nil); got != WhatsAppReceiptWithheld || client.sends != 0 {
		t.Fatalf("a receipt without a permit = %q, writes=%d", got, client.sends)
	}
}
