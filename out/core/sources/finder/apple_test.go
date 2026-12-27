package finder

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/portpowered/go-icloud/pkg/icloud"
)

type appleFixtureTransport func(*http.Request) (*http.Response, error)

func (transport appleFixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

type appleVerificationFixture struct {
	icloud.Client
	result     icloud.NativeAuthResult
	challenges int
}

func (f *appleVerificationFixture) Authenticate(context.Context, icloud.AuthenticateRequest) (*icloud.NativeAuthResult, error) {
	result := f.result
	return &result, nil
}

func (f *appleVerificationFixture) GetAuthenticationChallenge(_ context.Context, request icloud.NativeAuthRequest) (*icloud.NativeAuthResult, error) {
	f.challenges++
	return &icloud.NativeAuthResult{State: request.State}, nil
}

func (f *appleVerificationFixture) UseExistingTrustedDeviceCode(_ context.Context, request icloud.NativeAuthRequest) (*icloud.NativeAuthResult, error) {
	state := request.State
	state.DeliveryMethod = icloud.TwoFactorDeliveryTrustedDevice
	return &icloud.NativeAuthResult{State: state}, nil
}

func (f *appleVerificationFixture) VerifyTwoFactorCode(_ context.Context, request icloud.VerifyTwoFactorCodeRequest) (*icloud.NativeAuthResult, error) {
	if request.State.DeliveryMethod != icloud.TwoFactorDeliveryTrustedDevice || request.Auth.AccountID != "fixture-owner" {
		return nil, errors.New("wrong fixture verification route or account")
	}
	state := request.State
	if request.Code != "123456" {
		return &icloud.NativeAuthResult{State: state, RequiresTwoFactor: true, RequiresTwoStep: true}, nil
	}
	state.RequiresMFA = false
	return &icloud.NativeAuthResult{State: state, Success: true, TrustedSession: true}, nil
}

func TestAppleFindMyModernVerificationAcceptsBothSDKFlags(t *testing.T) {
	fixture := &appleVerificationFixture{result: icloud.NativeAuthResult{
		RequiresTwoFactor: true, RequiresTwoStep: true,
		State: icloud.NativeAuthState{RequiresMFA: true, AccountName: "apple@example.com",
			Auth:      icloud.AuthContext{AccountID: "fixture-owner", FindMyServiceURL: "https://fixture.icloud.com"},
			Challenge: icloud.NativeAuthChallenge{HasTrustedDevices: true}},
	}}
	apple := &Apple{sdk: fixture}
	proof, challenge, err := apple.Authenticate(t.Context(), "apple@example.com", "fixture-password")
	if err != nil || proof != nil || challenge == nil || fixture.challenges != 1 {
		t.Fatalf("modern MFA did not return a trusted-device challenge: %v", err)
	}
	if proof, err = apple.Verify(t.Context(), challenge, "000000"); err == nil || proof != nil {
		t.Fatal("a rejected verification code produced a session")
	}
	proof, err = apple.Verify(t.Context(), challenge, "123456")
	if err != nil || proof == nil || proof.AccountID != AccountID(AppleNetwork, "fixture-owner") || len(proof.Credentials) == 0 {
		t.Fatalf("accepted verification did not produce the exact account session: %v", err)
	}
}

func TestAppleFindMyLegacyVerificationDoesNotUseModernChallenge(t *testing.T) {
	fixture := &appleVerificationFixture{result: icloud.NativeAuthResult{
		RequiresTwoStep: true, State: icloud.NativeAuthState{RequiresMFA: true},
	}}
	apple := &Apple{sdk: fixture}
	proof, challenge, err := apple.Authenticate(t.Context(), "apple@example.com", "fixture-password")
	if err == nil || !strings.Contains(err.Error(), "icloud.com/find") || proof != nil || challenge != nil || fixture.challenges != 0 {
		t.Fatalf("legacy verification should direct the user to Apple without attempting modern verification: %v", err)
	}
}

func TestAppleFindMyUsesVerifiedDiscoveryAndOneSoundRequest(t *testing.T) {
	var requests int
	sdk, err := icloud.New(icloud.WithHTTPTransport(appleTransport{base: appleFixtureTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		if r.URL.Host != "fixture.icloud.com" {
			t.Fatalf("wrong service origin: %s", r.URL.Host)
		}
		output := `{"content":[{"id":"fixture-phone","name":"Example phone","deviceStatus":"offline","features":{"SND":true,"LOC":true},"location":{"latitude":45.4,"longitude":-75.6,"timeStamp":1790000000000}}],"serverContext":{"token":"fixture-context"}}`
		if requests == 2 {
			var payload struct{ Device string }
			err := json.NewDecoder(r.Body).Decode(&payload)
			if err != nil || payload.Device != "fixture-phone" || !strings.Contains(r.URL.Path, "playSound") {
				t.Fatalf("sound did not target the exact discovered device: %v %s", err, r.URL.Path)
			}
			output = "{}"
		} else if requests > 2 {
			t.Fatalf("unexpected extra provider request %d", requests)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(output))}, nil
	})}))
	if err != nil {
		t.Fatal(err)
	}
	token := "synthetic-session"
	raw, err := json.Marshal(icloud.AuthContext{AccountID: "fixture-owner", ClientID: "fixture-client",
		FindMyServiceURL: "https://fixture.icloud.com", SessionToken: &token, Headers: []icloud.Header{}})
	if err != nil {
		t.Fatal(err)
	}
	apple := &Apple{sdk: sdk}
	if _, err = apple.Open(t.Context(), AccountID(AppleNetwork, "other-owner"), raw); !errors.Is(err, ErrSignIn) || requests != 0 {
		t.Fatalf("mismatched account used provider credentials: %v, %d requests", err, requests)
	}
	session, err := apple.Open(t.Context(), AccountID(AppleNetwork, "fixture-owner"), raw)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	devices, err := session.Devices()
	if err != nil || len(devices) != 1 || !devices[0].CanPlaySound || devices[0].Name != "Example phone" ||
		devices[0].Status != "offline" || devices[0].Position == nil || devices[0].LastSeen.UnixMilli() != 1790000000000 {
		t.Fatalf("Apple device projection: %+v, %v", devices, err)
	}
	if err = session.PlaySound(t.Context(), "unknown-device"); err == nil || requests != 1 {
		t.Fatalf("unknown device caused a command: %v, %d requests", err, requests)
	}
	if err = session.PlaySound(t.Context(), devices[0].ID); err != nil || requests != 2 {
		t.Fatalf("Play Sound requests: %d, %v", requests, err)
	}
}

func TestAppleFindMyRejectsOutsideServiceOrigins(t *testing.T) {
	transport := appleTransport{base: appleFixtureTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("transport called for a disallowed origin")
		return nil, nil
	})}
	for _, target := range []string{"http://icloud.com", "https://icloud.com.attacker.invalid", "https://badicloud.com",
		"https://icloud.com:8443", "https://someone@icloud.com"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = transport.RoundTrip(req); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("unexpected error for %s: %v", target, err)
		}
	}
}
