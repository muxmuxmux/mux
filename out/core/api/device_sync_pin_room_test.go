package api

import (
	"testing"

	"most/core/localmx"
	"most/core/store"

	"maunium.net/go/mautrix/bridgev2/networkid"
)

func TestExactDeviceSyncPinRoomRequiresVerifiedReceiverKey(t *testing.T) {
	account := &store.Account{ID: "matrix:@owner:example.test", BridgeID: "matrix", LoginID: "@owner:example.test", Network: "matrix", Kind: "chat"}
	conv := &store.Conversation{Network: "matrix", AccountID: account.ID}
	for _, test := range []struct {
		receiver string
		bridge   string
		allowed  bool
	}{
		{"@owner:example.test", "matrix", true},
		{"", "matrix", false},
		{"@other:example.test", "matrix", false},
		{"@owner:example.test", "discord", false},
	} {
		conv.NativeID = string(localmx.RoomIDFor(test.bridge, networkid.PortalKey{ID: "!fixture:example.test", Receiver: networkid.UserLoginID(test.receiver)}))
		if got := exactDeviceSyncPinRoom(conv, account); got != test.allowed {
			t.Fatalf("receiver %q in %s: wanted %t got %t", test.receiver, test.bridge, test.allowed, got)
		}
	}
}
