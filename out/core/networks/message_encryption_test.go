//go:build !no_whatsapp && !no_messenger

package networks

import (
	"context"
	"testing"

	meta "go.mau.fi/mautrix-meta/pkg/connector"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/mautrix-meta/pkg/metaid"
	whatsapp "go.mau.fi/mautrix-whatsapp/pkg/connector"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
)

func TestMessageEncryptionUsesOnlyNativeSecureChatRoutes(t *testing.T) {
	ctx := context.Background()
	wa := &bridgev2.UserLogin{Client: &whatsapp.WhatsAppClient{}}
	ms := &bridgev2.UserLogin{Client: &meta.MetaClient{}}
	for destination, want := range map[networkid.PortalID]bool{
		"16135550101@s.whatsapp.net": true,
		"9999@lid":                   true,
		"12345@g.us":                 true,
		"status@broadcast":           false,
		"12345@newsletter":           false,
		"0@s.whatsapp.net":           false,
	} {
		portal := &bridgev2.Portal{Portal: &database.Portal{PortalKey: networkid.PortalKey{ID: destination}}}
		if got := whatsAppMessageEncryption(ctx, wa, portal); got != want || whatsAppMessageEncryption(ctx, ms, portal) {
			t.Fatalf("WhatsApp encryption for %s = %v, want %v", destination, got, want)
		}
	}
	for kind, want := range map[table.ThreadType]bool{
		table.ENCRYPTED_OVER_WA_ONE_TO_ONE: true,
		table.ENCRYPTED_OVER_WA_GROUP:      true,
		table.ONE_TO_ONE:                   false,
		table.GROUP_THREAD:                 false,
	} {
		portal := &bridgev2.Portal{Portal: &database.Portal{Metadata: &metaid.PortalMetadata{ThreadType: kind}}}
		if got := messengerMessageEncryption(ctx, ms, portal); got != want || messengerMessageEncryption(ctx, wa, portal) {
			t.Fatalf("Messenger encryption for %v = %v, want %v", kind, got, want)
		}
	}
}
