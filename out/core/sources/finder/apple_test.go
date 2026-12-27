package finder

import (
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
