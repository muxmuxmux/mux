package finder

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/oapi-codegen/nullable"
	"github.com/portpowered/go-icloud/pkg/icloud"
)

func TestAppleFindMyExpiredSessionRecoversOnlyForTheSameAccount(t *testing.T) {
	const renewedOrigin = "https://renewed-find.icloud.com"
	for _, tt := range []struct {
		name       string
		account    string
		service    string
		authStatus int
		legacy     bool
		wantErr    error
	}{
		{"recovers on a new Apple service", "fixture-owner", renewedOrigin, http.StatusOK, false, nil},
		{"legacy saved session", "fixture-owner", renewedOrigin, http.StatusOK, true, nil},
		{"different account", "fixture-other", renewedOrigin, http.StatusOK, false, ErrSignIn},
		{"missing service", "fixture-owner", "", http.StatusOK, false, ErrUnavailable},
		{"foreign service", "fixture-owner", "https://icloud.com.fixture.invalid", http.StatusOK, false, ErrUnavailable},
		{"unencrypted Apple service", "fixture-owner", "http://renewed-find.icloud.com", http.StatusOK, false, ErrUnavailable},
		{"transient provider error", "", "", http.StatusServiceUnavailable, false, ErrUnavailable},
		{"rejected saved credentials", "", "", http.StatusUnauthorized, false, ErrSignIn},
	} {
		t.Run(tt.name, func(t *testing.T) {
			oldFindCalls, newFindCalls, resumeCalls := 0, 0, 0
			token := "fixture-token"
			auth := icloud.AuthContext{AccountID: "fixture-owner", ClientID: "fixture-client", SessionToken: &token,
				FindMyServiceURL: "https://fixture-find.icloud.com", SetupServiceURL: "https://fixture-setup.icloud.com"}
			var encoded []byte
			var err error
			if tt.legacy {
				encoded, err = json.Marshal(auth)
			} else {
				encoded, err = json.Marshal(appleCredentials{AuthContext: auth,
					TrustToken: "fixture-trust", AccountCountryCode: nullable.NewNullableWithValue("CAN")})
			}
			if err != nil {
				t.Fatal(err)
			}
			sdk, err := icloud.New(icloud.WithHTTPTransport(appleTransport{base: appleFixtureTransport(func(r *http.Request) (*http.Response, error) {
				header := http.Header{"Content-Type": {"application/json"}}
				var output string
				var status int
				switch r.URL.Host {
				case "fixture-find.icloud.com":
					oldFindCalls++
					status, output = http.StatusUnauthorized, "{}"
				case "renewed-find.icloud.com":
					newFindCalls++
					status, output = http.StatusOK, `{"content":[{"id":"fixture-phone","fmlyShare":false}],"serverContext":{"token":"fixture-context"}}`
				case "fixture-setup.icloud.com":
					resumeCalls++
					if !strings.HasSuffix(r.URL.Path, "/accountLogin") {
						t.Fatalf("unexpected Apple setup operation %s", r.URL.Path)
					}
					var request struct {
						Token string `json:"dsWebAuthToken"`
						Trust string `json:"trustToken"`
					}
					if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Token != token ||
						(!tt.legacy && request.Trust != "fixture-trust") {
						t.Fatal("Apple session renewal omitted the saved credentials")
					}
					status, output = tt.authStatus, "{}"
					if status == http.StatusOK {
						output = fmt.Sprintf(`{"hsaTrustedBrowser":true,"dsInfo":{"dsid":%q},"webservices":{"findme":{"url":%q}}}`,
							tt.account, tt.service)
						header.Set("X-Apple-Session-Token", "fixture-rotated")
						header.Set("X-Apple-TwoSV-Trust-Token", "fixture-renewed-trust")
					}
				default:
					t.Fatalf("Apple recovery addressed an unexpected service: %s", r.URL.Host)
				}
				return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(output))}, nil
			})}))
			if err != nil {
				t.Fatal(err)
			}
			session, err := (&Apple{sdk: sdk}).Open(t.Context(), AccountID(AppleNetwork, auth.AccountID), encoded)
			if resumeCalls != 1 || !errors.Is(err, tt.wantErr) {
				t.Fatalf("open error = %v, want %v, renewal attempts = %d", err, tt.wantErr, resumeCalls)
			}
			if tt.wantErr != nil {
				if session != nil || oldFindCalls != 1 || newFindCalls != 0 {
					t.Fatal("failed renewal opened a second Find My session")
				}
				return
			}
			defer session.Close()
			devices, err := session.Devices()
			if err != nil || len(devices) != 1 || devices[0].ID != "fixture-phone" || oldFindCalls != 1 || newFindCalls != 1 {
				t.Fatalf("Find My did not resume the exact roster: %v, old/new reads = %d/%d", err, oldFindCalls, newFindCalls)
			}
			saved, err := session.Credentials()
			if err != nil {
				t.Fatal(err)
			}
			var renewed appleCredentials
			if err := json.Unmarshal(saved, &renewed); err != nil || renewed.SessionToken == nil ||
				*renewed.SessionToken != "fixture-rotated" || renewed.TrustToken != "fixture-renewed-trust" ||
				renewed.FindMyServiceURL != tt.service {
				t.Fatal("renewed credentials or exact Find My service were lost")
			}
		})
	}
}
