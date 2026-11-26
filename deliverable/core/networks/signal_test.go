//go:build !no_signal

package networks

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	signal "go.mau.fi/mautrix-signal/pkg/connector"
	"go.mau.fi/mautrix-signal/pkg/libsignalgo"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/types"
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

// TestSignalUsernameLink builds Signal's own username link from the account record's link data,
// in the form signalmeow decodes: 32 bytes of entropy, then the 16-byte server ID.
func TestSignalUsernameLink(t *testing.T) {
	entropy := bytes.Repeat([]byte{1}, 32)
	server := bytes.Repeat([]byte{2}, 16)
	link := signalUsernameLink("alice.01", entropy, server)
	if !strings.HasPrefix(link, "https://signal.me/#eu/") {
		t.Fatalf("link: %q", link)
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(link, "https://signal.me/#eu/"))
	if err != nil || len(raw) != 48 || !bytes.Equal(raw[:32], entropy) || !bytes.Equal(raw[32:], server) {
		t.Fatalf("decoded: %v %x", err, raw)
	}
	if signalUsernameLink("", entropy, server) != "" || signalUsernameLink("alice.01", entropy[:5], server) != "" {
		t.Error("no username or no link data, no link")
	}
	if n, _ := Get("signal"); n.OwnHandle == nil {
		t.Error("Signal reads its own handle")
	}
}

// Signal's wake check (chat-networks.md "Signal"): a keepalive that fails within its wait is
// unanswered, so the core resets the websockets; an answered one, or a check whose time ran out,
// is not. A login that is not Signal's is not checked.
func TestSignalWakeCheck(t *testing.T) {
	if n, _ := Get("signal"); n.Wake == nil || n.Reset == nil {
		t.Fatal("Signal needs a wake check for its reset to run")
	}
	if n, _ := Get("signal"); n.KeepaliveWanted == nil || n.KeepaliveWanted(&bridgev2.UserLogin{}) {
		t.Error("Signal must not schedule keepalive wake-ups of its own")
	}
	if got := signalKeepalive(context.Background(), func(context.Context) error { return nil }); got != (WakeResult{Checked: true}) {
		t.Errorf("answered: %+v", got)
	}
	if got := signalKeepalive(context.Background(), func(context.Context) error { return errors.New("closed") }); got != (WakeResult{Checked: true, Unanswered: true}) {
		t.Errorf("failed: %+v", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := signalKeepalive(ctx, func(c context.Context) error { return c.Err() }); got.Unanswered {
		t.Errorf("the check ran out of time, which is not unanswered: %+v", got)
	}
	if got := wakeSignal(context.Background(), &bridgev2.UserLogin{}); got != (WakeResult{}) {
		t.Errorf("a login without a Signal client: %+v", got)
	}
}

func TestSignalCachedAboutText(t *testing.T) {
	if text := signalAboutText(nil); text != "" {
		t.Fatalf("missing profile gave %q", text)
	}
	contact := &types.Recipient{}
	contact.Profile.About = " Out riding "
	contact.Profile.AboutEmoji = "🚲"
	if text := signalAboutText(contact); text != "" {
		t.Fatalf("unfetched profile gave %q", text)
	}
	contact.Profile.FetchedAt = time.Unix(100, 0)
	if text := signalAboutText(contact); text != "🚲 Out riding" {
		t.Fatalf("valid profile gave %q", text)
	}
	contact.Blocked = true
	if text := signalAboutText(contact); text != "" {
		t.Fatalf("blocked profile gave %q", text)
	}
	contact.Blocked = false
	contact.Profile.About, contact.Profile.AboutEmoji = "", ""
	if text := signalAboutText(contact); text != "" {
		t.Fatalf("cleared profile gave %q", text)
	}
}
