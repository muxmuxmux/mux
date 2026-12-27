package api

import (
	"strings"
	"testing"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/localmx"
	"most/core/store"
)

type pairedHistoryFixture struct {
	bridgev2.NetworkAPI
	user, realm string
}

func (f pairedHistoryFixture) PairedHistoryPrincipal() (string, string) { return f.user, f.realm }

func TestDeviceSyncAccountHistoryRequiresAnExactProviderIdentity(t *testing.T) {
	const mxid = "@alice:example.org"
	account := &store.Account{ID: "matrix:" + mxid, Kind: "chat", Network: "matrix", BridgeID: "matrix", LoginID: mxid}
	device, peer := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, tt := range []struct {
		name, user, bridge, realm string
		want                      bool
	}{
		{"exact login", mxid, "matrix", "https://example.org/matrix", true},
		{"other principal", "@bob:example.org", "matrix", "https://example.org/matrix", false},
		{"other namespace", mxid, "messenger", "https://example.org/matrix", false},
		{"unverified namespace", mxid, "matrix", "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			login := &bridgev2.UserLogin{UserLogin: &database.UserLogin{UserMXID: localmx.OwnerMXID,
				ID: networkid.UserLoginID(mxid), BridgeID: networkid.BridgeID(tt.bridge)}}
			login.Client = pairedHistoryFixture{user: tt.user, realm: tt.realm}
			principal, ok := pairedHistoryAccountPrincipal(account, login)
			if ok != tt.want {
				t.Fatalf("principal eligible=%t, want %t", ok, tt.want)
			}
			if ok {
				proof := principal.proof(device, peer)
				if proof != principal.proof(peer, device) || len(proof) != 64 || proof == principal.proof(device, strings.Repeat("f", 64)) {
					t.Fatal("proof is not bound to the same two peers")
				}
				principal.realm = "https://example.org/another-api"
				if proof == principal.proof(device, peer) {
					t.Fatal("API base path did not bind the account namespace")
				}
			}
		})
	}
}
