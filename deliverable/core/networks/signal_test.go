//go:build !no_signal

package networks

import (
	"testing"

	"go.mau.fi/mautrix-signal/pkg/libsignalgo"
	signal "go.mau.fi/mautrix-signal/pkg/connector"
	"maunium.net/go/mautrix/bridgev2"
)

// TestSignalRegistered checks the Signal network (chat-networks.md "Signal"): only the linked-device
// QR login is offered and recommended, nothing that would register most as the primary device.
func TestSignalRegistered(t *testing.T) {
	n, err := Get("signal")
	if err != nil {
		t.Fatal(err)
	}
	if n.DisplayName != "Signal" || n.NeedsConfig(&Settings{}) != "" {
		t.Errorf("unexpected network: %+v", n)
	}
	s := &Settings{DeviceName: "most on Pixel"}
	connector, err := n.New(s)
	if err != nil {
		t.Fatal(err)
	}
	sc, ok := connector.(*signal.SignalConnector)
	if !ok {
		t.Fatalf("connector is %T", connector)
	}
	if sc.Config.DeviceName != "most on Pixel" {
		t.Errorf("device name = %q", sc.Config.DeviceName)
	}
	flows := n.Flows(connector)
	if len(flows) != 1 || flows[0].ID != "qr" || flows[0].Name != "Link as a device" || n.Recommended != "qr" || n.RecommendReason == "" {
		t.Errorf("offered flows = %+v, recommended %q", flows, n.Recommended)
	}
	for _, f := range connector.GetLoginFlows() {
		if f.ID != "qr" && n.OffersFlow(f.ID) {
			t.Errorf("connector flow %q is offered; only the linked-device QR login may be", f.ID)
		}
	}
	for _, id := range []string{"register", "primary", "bogus"} {
		if n.OffersFlow(id) {
			t.Errorf("flow %q is offered", id)
		}
	}

	qr := &bridgev2.LoginStep{Type: bridgev2.LoginStepTypeDisplayAndWait, StepID: signal.LoginStepQR, Instructions: "Scan the QR code"}
	n.AdjustLoginStep(qr)
	if qr.Instructions != SignalQRInstructions {
		t.Errorf("QR step instructions = %q", qr.Instructions)
	}
	done := &bridgev2.LoginStep{Type: bridgev2.LoginStepTypeComplete, StepID: signal.LoginStepComplete, Instructions: "Done"}
	n.AdjustLoginStep(done)
	if done.Instructions != "Done" {
		t.Errorf("complete step changed: %q", done.Instructions)
	}
	if n.Reset(&bridgev2.UserLogin{}) {
		t.Error("a login without a Signal client was reset")
	}
}

// TestLibsignalLoads calls into the linked Rust libsignal-ffi.
func TestLibsignalLoads(t *testing.T) {
	key, err := libsignalgo.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	pub, err := key.GetPublicKey()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := pub.Serialize()
	if err != nil || len(raw) != 33 {
		t.Fatalf("public key = %x, %v", raw, err)
	}
	if libsignalgo.Version != "v0.106.1" {
		t.Errorf("libsignalgo expects libsignal %s; update build-libsignal.sh and deps.lock", libsignalgo.Version)
	}
}
