package finder

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/portpowered/go-icloud/pkg/icloud"
)

func TestAppleFindMyValidatesSavedWebSessionBeforeTokenRenewal(t *testing.T) {
	const trusted = `{"hsaTrustedBrowser":true,"dsInfo":{"dsid":"fixture-owner"},"webservices":{"findme":{"url":"https://renewed-find.icloud.com"}}}`
	const roster = `{"content":[{"id":"fixture-phone","fmlyShare":false}],"serverContext":{"token":"fixture-context"}}`
	deadline := time.Now().Add(time.Hour).Truncate(time.Second)
	for _, tc := range []struct {
		name           string
		status         int
		body           string
		retryAfter     string
		fallbackStatus int
		operations     []string
		errorKind      string
	}{
		{name: "a valid cookie avoids token renewal refused with 421", status: 200, body: trusted,
			fallbackStatus: 421, operations: []string{"expired Find My", "validate", "renewed Find My"}},
		{name: "a rejected cookie permits the standard token renewal", status: 401, fallbackStatus: 200,
			operations: []string{"expired Find My", "validate", "accountLogin", "renewed Find My"}},
		{name: "rate limit ends the operation", status: 429, fallbackStatus: 200,
			operations: []string{"expired Find My", "validate"}, errorKind: "rate-limited"},
		{name: "explicit retry time ends the operation", status: 503, retryAfter: deadline.UTC().Format(http.TimeFormat),
			fallbackStatus: 200, operations: []string{"expired Find My", "validate"}, errorKind: "rate-limited"},
		{name: "account mismatch", status: 200, body: strings.Replace(trusted, "fixture-owner", "fixture-other", 1),
			operations: []string{"expired Find My", "validate"}, errorKind: "authentication-required"},
		{name: "unsafe service", status: 200, body: strings.Replace(trusted, "https://renewed-find.icloud.com",
			"https://icloud.com.fixture.invalid", 1),
			operations: []string{"expired Find My", "validate"}, errorKind: "blocked-origin"},
		{name: "pending terms", status: 200, body: `{"termsUpdateNeeded":true,` + trusted[1:],
			operations: []string{"expired Find My", "validate"}, errorKind: "terms-required"},
		{name: "pending MFA without HSA version", status: 200, body: `{"hsaChallengeRequired":true,` + trusted[1:],
			operations: []string{"expired Find My", "validate"}, errorKind: "authentication-required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			token := "fixture-token"
			credential := appleCredentials{AuthContext: icloud.AuthContext{
				AccountID: "fixture-owner", ClientID: "fixture-client", SessionToken: &token,
				FindMyServiceURL: "https://fixture-find.icloud.com", SetupServiceURL: "https://fixture-setup.icloud.com",
				Cookies: []icloud.AuthCookie{{Name: "X-APPLE-WEBAUTH-TOKEN", Value: "fixture-web-token",
					Domain: "fixture-setup.icloud.com", Path: "/", HostOnly: true, Secure: true}},
			}}
			encoded, err := json.Marshal(credential)
			if err != nil {
				t.Fatal(err)
			}
			var operations []string
			var persisted []byte
			sdk, err := icloud.New(icloud.WithHTTPTransport(appleTransport{base: appleFixtureTransport(func(request *http.Request) (*http.Response, error) {
				status, body := 200, "{}"
				headers := http.Header{"Content-Type": {"application/json"}}
				switch request.URL.Host {
				case "fixture-find.icloud.com":
					operations = append(operations, "expired Find My")
					status = 401
				case "renewed-find.icloud.com":
					operations = append(operations, "renewed Find My")
					body = roster
					if len(persisted) == 0 {
						t.Fatal("opened Find My before saving verified Apple authentication")
					}
				case "fixture-setup.icloud.com":
					switch request.URL.Path {
					case "/setup/ws/1/validate":
						operations = append(operations, "validate")
						cookie, err := request.Cookie("X-APPLE-WEBAUTH-TOKEN")
						if err != nil || cookie.Value != "fixture-web-token" {
							t.Fatal("validation did not use the existing Apple-scoped web cookie")
						}
						status = tc.status
						if tc.body != "" {
							body = tc.body
						}
						if tc.retryAfter != "" {
							headers.Set("Retry-After", tc.retryAfter)
						}
					case "/setup/ws/1/accountLogin":
						operations = append(operations, "accountLogin")
						status = tc.fallbackStatus
						if status == 200 {
							body = trusted
						}
					default:
						t.Fatal("unexpected Apple account operation")
					}
				default:
					t.Fatal("unexpected Apple host")
				}
				return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}))
			if err != nil {
				t.Fatal(err)
			}
			session, err := (&Apple{sdk: sdk}).Open(t.Context(), AccountID(AppleNetwork, credential.AccountID), encoded,
				func(saved []byte) error { persisted = saved; return nil })
			if !slices.Equal(operations, tc.operations) {
				t.Fatalf("operations = %v, want %v", operations, tc.operations)
			}
			if tc.errorKind != "" {
				var failure *AppleRefreshFailure
				if session != nil || len(persisted) != 0 || !errors.As(err, &failure) || failure.Kind != tc.errorKind {
					t.Fatalf("wanted safe %s failure without installing a session, got %v", tc.errorKind, err)
				}
				if tc.errorKind == "rate-limited" {
					var retry *RetryAfter
					if failure.Status != tc.status || !errors.As(err, &retry) || retry.Fallback != (tc.retryAfter == "") ||
						(tc.retryAfter != "" && !retry.At.Equal(deadline)) {
						t.Fatal("validation lost the provider's retry advice")
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			var saved appleCredentials
			if err := json.Unmarshal(persisted, &saved); err != nil || saved.AccountID != credential.AccountID ||
				saved.FindMyServiceURL != "https://renewed-find.icloud.com" {
				t.Fatal("did not persist the verified same-account Find My service")
			}
		})
	}
}
