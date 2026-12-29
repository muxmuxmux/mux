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

func TestAppleFindMySavesOrdinaryCredentialRotations(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		name := "saved renewal metadata"
		if legacy {
			name = "legacy AuthContext"
		}
		t.Run(name, func(t *testing.T) {
			auth := icloud.AuthContext{AccountID: "fixture-owner", ClientID: "fixture-client",
				FindMyServiceURL: "https://fixture-find.icloud.com", SetupServiceURL: "https://fixture-setup.icloud.com"}
			var saved []byte
			var err error
			if legacy {
				saved, err = json.Marshal(auth)
			} else {
				token := "fixture-initial-token"
				auth.SessionToken = &token
				saved, err = json.Marshal(appleCredentials{AuthContext: auth, TrustToken: "fixture-initial-trust"})
			}
			if err != nil {
				t.Fatal(err)
			}
			requests := 0
			sdk, err := icloud.New(icloud.WithHTTPTransport(appleTransport{base: appleFixtureTransport(func(r *http.Request) (*http.Response, error) {
				requests++
				header := http.Header{"Content-Type": {"application/json"}}
				if requests == 5 {
					var renewal struct {
						Token string `json:"dsWebAuthToken"`
						Trust string `json:"trustToken"`
					}
					if r.URL.Host != "fixture-setup.icloud.com" || !strings.HasSuffix(r.URL.Path, "/accountLogin") ||
						json.NewDecoder(r.Body).Decode(&renewal) != nil ||
						renewal.Token != "fixture-refreshed-token" || renewal.Trust != "fixture-refreshed-trust" {
						t.Fatal("renewal failed to use the latest same-account credentials")
					}
					body := `{"hsaTrustedBrowser":true,"dsInfo":{"dsid":"fixture-owner"},"webservices":{"findme":{"url":"https://fixture-find.icloud.com"}}}`
					return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
				}
				if r.URL.Host != "fixture-find.icloud.com" {
					t.Fatalf("unexpected service: %s", r.URL.Host)
				}
				status := http.StatusOK
				body := `{"content":[{"id":"fixture-phone","fmlyShare":false}],"serverContext":{"token":"fixture-context"}}`
				switch requests {
				case 1:
					header.Set("X-Apple-Session-Token", "fixture-open-token")
					header.Set("X-Apple-TwoSV-Trust-Token", "fixture-open-trust")
					header.Set("X-Apple-ID-Account-Country", "CAN")
					header.Add("Set-Cookie", "fixture_old=scope; Path=/; Secure; Max-Age=3600")
				case 2:
					header.Set("X-Apple-Session-Token", "fixture-refreshed-token")
					header.Set("X-Apple-TwoSV-Trust-Token", "fixture-refreshed-trust")
					header.Set("X-Apple-ID-Account-Country", "USA")
					header.Add("Set-Cookie", "fixture_current=scope; Path=/; Secure; Max-Age=3600")
					header.Add("Set-Cookie", "fixture_old=; Path=/; Secure; Max-Age=0")
				case 3:
					status, body = http.StatusServiceUnavailable, "{}"
					header.Set("X-Apple-Session-Token", "fixture-failed-token")
					header.Add("Set-Cookie", "fixture_current=; Path=/; Secure; Max-Age=0")
				case 4:
					status, body = http.StatusUnauthorized, "{}"
				case 6:
					// Read the same account again after renewal.
				default:
					t.Fatal("credential persistence issued an unexpected request")
				}
				return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}))
			if err != nil {
				t.Fatal(err)
			}
			session, err := (&Apple{sdk: sdk}).Open(t.Context(), AccountID(AppleNetwork, auth.AccountID), saved, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()

			read := func(token, trust, country string) appleCredentials {
				t.Helper()
				bytes, err := session.Credentials()
				if err != nil {
					t.Fatal(err)
				}
				var current appleCredentials
				if err := json.Unmarshal(bytes, &current); err != nil {
					t.Fatal(err)
				}
				accountCountry, err := current.AccountCountryCode.Get()
				if err != nil || current.SessionToken == nil || *current.SessionToken != token ||
					current.TrustToken != trust || accountCountry != country ||
					current.AccountID != auth.AccountID || current.FindMyServiceURL != auth.FindMyServiceURL {
					t.Fatal("the saved session lost a rotation or changed its account or service")
				}
				return current
			}

			read("fixture-open-token", "fixture-open-trust", "CAN")
			if _, err := session.Refresh(t.Context()); err != nil {
				t.Fatal(err)
			}
			refreshed := read("fixture-refreshed-token", "fixture-refreshed-trust", "USA")
			if len(refreshed.Cookies) != 1 || refreshed.Cookies[0].Name != "fixture_current" ||
				refreshed.Cookies[0].Domain != "fixture-find.icloud.com" ||
				refreshed.Cookies[0].Expires == nil || !refreshed.Cookies[0].Expires.After(time.Now()) {
				t.Fatal("the saved session lost the SDK's cookie scope or expiry")
			}
			if _, err := session.Refresh(t.Context()); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("transient Find My error = %v", err)
			}
			afterFailure := read("fixture-refreshed-token", "fixture-refreshed-trust", "USA")
			if len(afterFailure.Cookies) != 1 || afterFailure.Cookies[0].Name != "fixture_current" || requests != 3 {
				t.Fatal("a failed read replaced the last successful credential snapshot")
			}
			if _, err := session.Refresh(t.Context()); !errors.Is(err, ErrSignIn) {
				t.Fatalf("expired Find My session error = %v", err)
			}
			resumed, err := session.(*appleSession).Resume(t.Context(), nil)
			if err != nil || requests != 6 {
				t.Fatalf("could not resume the rotated credentials: %v", err)
			}
			defer resumed.Close()
		})
	}
}

func TestAppleFindMyRotationKeepsOnlyExactSuccessfulResponseMetadata(t *testing.T) {
	const host = "fixture-find.icloud.com"
	const valid = "https://" + host
	token := icloud.Header{Name: "X-Apple-Session-Token", Value: "fixture-token"}
	responses := []icloud.ResponseMetadata{
		{CookieScopeURL: valid + "/find?label=fixture", StatusCode: http.StatusOK,
			Headers: []icloud.Header{token, {Name: "Set-Cookie", Value: "fixture_cookie=ignored"},
				{Name: "X-Apple-TwoSV-Trust-Token", Value: "fixture\nmalformed"},
				{Name: "X-Apple-ID-Account-Country", Value: "CAN"},
				{Name: "X-Apple-ID-Account-Country", Value: "USA"}}},
		{CookieScopeURL: valid, StatusCode: http.StatusUnauthorized, Headers: []icloud.Header{token}},
		{CookieScopeURL: "https://other.icloud.com", StatusCode: http.StatusOK, Headers: []icloud.Header{token}},
		{CookieScopeURL: "http://" + host, StatusCode: http.StatusOK, Headers: []icloud.Header{token}},
		{CookieScopeURL: valid + ":8443", StatusCode: http.StatusOK, Headers: []icloud.Header{token}},
	}
	got := appleFindMyRotations(host, responses)
	if len(got) != 1 || got[0].CookieScopeURL != valid ||
		!slices.Equal(got[0].Headers, []icloud.Header{token}) {
		t.Fatal("unexpected metadata escaped the exact Find My response scope")
	}
}
