package finder

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/portpowered/go-icloud/pkg/icloud"
)

// The synthetic sign-in start response comes from go-icloud's auth-srp-sms-mfa replay
// fixture at the pinned revision 694bb2eed1e8. The SDK handles authentication normally.
const appleSyntheticSignInStart = `{"salt":"AAECAwQFBgcICQoLDA0ODw==","b":"idr/7GO896ecNFBysXRwP0bg8guA9UC8P33a51Q6uphuUxRTacHzuei3DeMygW7DRXR9dArZzaY4/zUkZvo2kWeK+jI82/UvdJBEN57Hq6VvJji8wIcTcCDcIq4mikd87Yw50xFouOwO5I8Nz/FEOFr0h8h+WoIkUoEhvlA5GpEMhAIDPAvBa6mlaygT6ezf5RZ1+ZBZbGLM+5rz4luD6zsaNM4niamly8wGcBL7CHOW/Y+vHNtmLdYmZPMi1J6CKFt9j1k+6ymeL/STFa4TEJwepnFpQZR7WNyZFVWhgspBADbxfXQPT7b0UzUpCAZm6hDGEFPbk0owkSEzz9cnPQ==","c":"synthetic-challenge","iteration":1000,"protocol":"s2k"}`

func TestAppleFindMySDKFallbackWaitsForExplicitTextDestination(t *testing.T) {
	var blocked, pausedToken, delivered, challengeReads int
	guard := appleTransport{base: appleFixtureTransport(func(r *http.Request) (*http.Response, error) {
		status := http.StatusOK
		headers := http.Header{"Content-Type": {"application/json"}}
		body := `{}`
		switch r.URL.Path {
		case "/appleauth/auth/authorize/signin":
		case "/appleauth/auth/signin/init":
			body = appleSyntheticSignInStart
		case "/appleauth/auth/signin/complete":
			status = http.StatusConflict
			headers.Set("X-Apple-Session-Token", "synthetic-paused-token")
			body = `{"authType":"hsa2"}`
		case "/setup/ws/1/accountLogin":
			pausedToken++
			status = http.StatusUnauthorized
		case "/appleauth/auth":
			challengeReads++
			if challengeReads > 2 {
				// The SDK reads the verification methods and checks for security keys
				// during Authenticate. Further reads of this challenge are unavailable.
				status = http.StatusServiceUnavailable
				break
			}
			body = `{"mode":"sms","phoneNumberVerification":{"trustedPhoneNumbers":[{"id":41,"numberWithDialCode":"••••0101","pushMode":"sms"},{"id":42,"numberWithDialCode":"••••0102","pushMode":"sms"}]}}`
		case appleSMSDeliveryPath:
			delivered++
			var payload struct {
				Mode        string `json:"mode"`
				PhoneNumber struct {
					ID int `json:"id"`
				} `json:"phoneNumber"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || r.Method != http.MethodPut ||
				payload.Mode != "sms" || payload.PhoneNumber.ID != 42 {
				t.Fatalf("delivery traveled to a different destination or operation: %v", err)
			}
		default:
			t.Fatalf("unexpected provider request: %s %s", r.Method, r.URL.Path)
		}
		return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	sdk, err := icloud.New(icloud.WithHTTPTransport(appleFixtureTransport(func(r *http.Request) (*http.Response, error) {
		response, err := guard.RoundTrip(r)
		if response != nil && response.Header.Get("X-Mux-Local-Policy") == "sms-delivery-requires-selection" {
			blocked++
		}
		return response, err
	})))
	if err != nil {
		t.Fatal(err)
	}
	apple := &Apple{sdk: sdk}
	proof, challenge, err := apple.Authenticate(t.Context(), "apple@example.com", "fixture-password")
	if err != nil || proof != nil || challenge == nil || challenge.AwaitingCode() ||
		pausedToken != 1 || blocked != 1 || delivered != 0 || challengeReads != 2 {
		t.Fatalf("expected one SDK challenge retrieval and no SMS: %v (paused %d, blocked %d, delivered %d, challenge reads %d)",
			err, pausedToken, blocked, delivered, challengeReads)
	}
	choices := challenge.Prompt().Options
	if len(choices) != 2 || !strings.HasSuffix(choices[1], "0102") {
		t.Fatalf("the genuine challenge choices were lost: %v", choices)
	}
	if err := apple.SelectVerification(t.Context(), challenge, choices[1]); err != nil ||
		!challenge.Prompt().TextCodeRequested || delivered != 1 {
		t.Fatalf("Apple did not accept exactly one SMS for the chosen phone: %v", err)
	}
}

func TestAppleFindMyTextPermissionBindsPhoneAndSingleRequest(t *testing.T) {
	permission := &appleSMSPermission{phone: json.RawMessage(`42`)}
	ctx := context.WithValue(t.Context(), appleSMSPermissionKey{}, permission)
	for i, request := range []struct {
		endpoint string
		body     string
		want     bool
	}{
		{"https://idmsa.apple.com" + appleSMSDeliveryPath, `{"phoneNumber":{"id":41},"mode":"sms"}`, false},
		{"https://apple.com" + appleSMSDeliveryPath, `{"phoneNumber":{"id":42},"mode":"sms"}`, false},
		{"https://idmsa.apple.com" + appleSMSDeliveryPath, `{"phoneNumber":{"id":42},"mode":"sms"}`, true},
		{"https://idmsa.apple.com" + appleSMSDeliveryPath, `{"phoneNumber":{"id":42},"mode":"sms"}`, false},
	} {
		r, err := http.NewRequestWithContext(ctx, http.MethodPut, request.endpoint, strings.NewReader(request.body))
		if err != nil {
			t.Fatal(err)
		}
		if allowed := allowedAppleSMS(r); allowed != request.want {
			t.Fatalf("permission check %d: allowed %v, want %v", i, allowed, request.want)
		}
	}
}
