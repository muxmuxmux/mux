package finder

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/oapi-codegen/nullable"
	"github.com/portpowered/go-icloud/pkg/icloud"
)

func checkAppleFindMyLocateRequest(t *testing.T, r *http.Request, locate bool) {
	t.Helper()
	var payload struct {
		ClientContext struct {
			ShouldLocate   *bool  `json:"shouldLocate"`
			SelectedDevice string `json:"selectedDevice"`
			Family         bool   `json:"fmly"`
		} `json:"clientContext"`
		IsUpdatingAllLocations *bool `json:"isUpdatingAllLocations"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	client := payload.ClientContext
	if !client.Family {
		t.Fatal("the exact Find My account must request devices available through Family Sharing")
	}
	if locate {
		if !strings.HasSuffix(r.URL.Path, "/refreshClient") || client.ShouldLocate == nil || !*client.ShouldLocate ||
			client.SelectedDevice != "all" || payload.IsUpdatingAllLocations == nil || !*payload.IsUpdatingAllLocations {
			t.Fatal("expected the bounded provider refresh to locate the devices")
		}
	} else if !strings.HasSuffix(r.URL.Path, "/initClient") || client.ShouldLocate != nil ||
		client.SelectedDevice != "" || payload.IsUpdatingAllLocations != nil {
		t.Fatal("the initial discovery request unexpectedly asked to locate devices")
	}
}

func TestAppleFindMyColdCheckLocatesOnce(t *testing.T) {
	for _, tc := range []struct {
		name                              string
		familyWaiting, familyStillWaiting bool
		familyShared, emptyContext        bool
		locationCapability                string
	}{
		{name: "cold roster and one locate", locationCapability: `,"LOC":true`},
		{name: "reuse initial family locate", familyWaiting: true, familyShared: true, locationCapability: `,"LOC":true`},
		{name: "one locate even when family starts loading", familyStillWaiting: true, locationCapability: `,"LOC":true`},
		{name: "owned point with no location capability flag"},
		{name: "family point with no location capability flag", familyShared: true},
		{name: "explicit location disable overrides returned point", locationCapability: `,"LOC":false`},
		{name: "no locating request without a continuation", emptyContext: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const roster = `{"content":[{"id":"fixture-tablet","name":"Tablet","deviceClass":"iPad","features":{"LOC":true},"fmlyShare":%t}],"serverContext":%s%s}`
			const waiting = `,"userInfo":{"hasMembers":true,"membersInfo":{"member":{"deviceFetchStatus":"LOADING"}}}`
			auth := icloud.AuthContext{AccountID: "fixture-owner", ClientID: "fixture-client",
				FindMyServiceURL: "https://fixture-find.icloud.com"}
			encoded, err := json.Marshal(auth)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			sdk, err := icloud.New(icloud.WithHTTPTransport(appleTransport{base: appleFixtureTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls > 2 {
					t.Fatal("the cold check exceeded its provider request budget")
				}
				checkAppleFindMyLocateRequest(t, r, calls == 2)
				server, family := `{"token":"fixture-context"}`, ""
				if tc.emptyContext {
					server = "{}"
				}
				if tc.familyWaiting && calls == 1 || tc.familyStillWaiting && calls == 2 {
					family = waiting
				}
				output := fmt.Sprintf(roster, tc.familyShared, server, family)
				if calls == 2 {
					output = fmt.Sprintf(`{"content":[{"id":"fixture-tablet","name":"Tablet","deviceClass":"iPad","features":{"SND":true%s},"fmlyShare":%t,`+
						`"location":{"latitude":40,"longitude":-70,"timeStamp":1700000000000,"isOld":false,"locationFinished":true}}],"serverContext":%s%s}`,
						tc.locationCapability, tc.familyShared, server, family)
				}
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
					Body: io.NopCloser(strings.NewReader(output))}, nil
			})}))
			if err != nil {
				t.Fatal(err)
			}
			opened, err := (&Apple{sdk: sdk}).Open(t.Context(), AccountID(AppleNetwork, auth.AccountID), encoded, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer opened.Close()
			expectedOpenCalls := 1
			if tc.familyWaiting {
				expectedOpenCalls = 2
			}
			if calls != expectedOpenCalls {
				t.Fatalf("open made %d provider requests, want %d", calls, expectedOpenCalls)
			}
			devices, err := opened.(*appleSession).LocationsAfterOpen(t.Context())
			expectedCalls := 2
			if tc.emptyContext {
				expectedCalls = 1
			}
			if err != nil || calls != expectedCalls || len(devices) != 1 || devices[0].ID != "fixture-tablet" {
				t.Fatalf("cold check: %d requests, %d devices, error %v", calls, len(devices), err)
			}
			device := devices[0]
			if device.FamilyShared != tc.familyShared || device.AccountOwned == tc.familyShared || device.DeviceType != "iPad" ||
				(tc.familyShared && device.CanPlaySound) {
				t.Fatal("location handling changed the authenticated device relationship, type, or sound capability")
			}
			position := device.Position
			disabled := strings.Contains(tc.locationCapability, "false")
			if !disabled && !tc.emptyContext {
				if position == nil || position.Lat != 40 || position.Lng != -70 || devices[0].LastSeen.UnixMilli() != 1700000000000 {
					t.Fatal("failed to project Apple's location and report time")
				}
			} else if position != nil || device.LocationDisabled != disabled {
				t.Fatal("a missing or explicitly disabled provider location was projected incorrectly")
			}
		})
	}
}

func TestAppleFindMyRateLimitKeepsFullRetryAfter(t *testing.T) {
	for _, explicit := range []bool{true, false} {
		token := "synthetic-session"
		auth := icloud.AuthContext{AccountID: "fixture-owner", ClientID: "fixture-client",
			FindMyServiceURL: "https://fixture-find.icloud.com", SessionToken: &token}
		encoded, err := json.Marshal(auth)
		if err != nil {
			t.Fatal(err)
		}
		calls := 0
		deadline := time.Now().Add(10 * time.Hour).Truncate(time.Second)
		sdk, err := icloud.New(icloud.WithHTTPTransport(appleTransport{base: appleFixtureTransport(func(*http.Request) (*http.Response, error) {
			calls++
			header := http.Header{"Content-Type": {"application/json"}}
			if explicit {
				header.Set("Retry-After", deadline.UTC().Format(http.TimeFormat))
			}
			return &http.Response{StatusCode: http.StatusTooManyRequests, Header: header,
				Body: io.NopCloser(strings.NewReader("{}"))}, nil
		})}))
		if err != nil {
			t.Fatal(err)
		}
		_, err = (&Apple{sdk: sdk}).Open(t.Context(), AccountID(AppleNetwork, auth.AccountID), encoded, nil)
		var retry *RetryAfter
		var failure *AppleRefreshFailure
		if calls != 1 || !errors.As(err, &retry) || !errors.As(err, &failure) || failure.Status != 429 || retry.Fallback == explicit {
			t.Fatalf("provider rate limit lost its source: %d requests, %v", calls, err)
		}
		if explicit && !retry.At.Equal(deadline) {
			t.Fatalf("provider deadline = %v, expected %v", retry.At, deadline)
		}
	}
}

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
		{"Apple setup refuses renewal with 421", "", "", http.StatusMisdirectedRequest, false, ErrUnavailable},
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
					checkAppleFindMyLocateRequest(t, r, newFindCalls == 2)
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
			var persisted []byte
			session, err := (&Apple{sdk: sdk}).Open(t.Context(), AccountID(AppleNetwork, auth.AccountID), encoded, func(credential []byte) error {
				persisted = credential
				return nil
			})
			if resumeCalls != 1 || !errors.Is(err, tt.wantErr) {
				t.Fatalf("open error = %v, want %v, renewal attempts = %d", err, tt.wantErr, resumeCalls)
			}
			if tt.wantErr != nil {
				if len(persisted) != 0 {
					t.Fatal("a rejected renewal reached the credential store")
				}
				var failure *AppleRefreshFailure
				if !errors.As(err, &failure) {
					t.Fatal("failed renewal lost its safe stage")
				}
				if tt.authStatus != http.StatusOK &&
					(failure.Stage != "renew" || failure.Status != tt.authStatus) {
					t.Fatal("renewal failure lost its phase or HTTP status")
				}
				if tt.authStatus == http.StatusMisdirectedRequest && failure.Kind != "renewal-refused" {
					t.Fatalf("incorrect 421 renewal classification: %s", failure.Kind)
				}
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
			if _, err := session.(*appleSession).LocationsAfterOpen(t.Context()); err != nil || newFindCalls != 2 || resumeCalls != 1 {
				t.Fatalf("renewal did not complete one cold locate: %v, renewals = %d, new reads = %d", err, resumeCalls, newFindCalls)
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
			var stored appleCredentials
			if err := json.Unmarshal(persisted, &stored); err != nil || stored.SessionToken == nil ||
				*stored.SessionToken != *renewed.SessionToken || stored.FindMyServiceURL != renewed.FindMyServiceURL {
				t.Fatal("the verified rotation was not saved")
			}
		})
	}
}

func TestAppleFindMySavesRenewalBeforeDeviceServiceRecovers(t *testing.T) {
	for _, tc := range []struct {
		name      string
		warm      bool
		writeFail bool
	}{
		{name: "cold open"},
		{name: "existing foreground session", warm: true},
		{name: "credential store unavailable", writeFail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const owner = "fixture-owner"
			const roster = `{"content":[{"id":"fixture-phone","fmlyShare":false}],"serverContext":{"token":"fixture-context"}}`
			accountID := AccountID(AppleNetwork, owner)
			oldToken := "fixture-expired"
			oldCredentials, err := json.Marshal(appleCredentials{AuthContext: icloud.AuthContext{
				AccountID: owner, ClientID: "fixture-client", SessionToken: &oldToken,
				FindMyServiceURL: "https://fixture-find.icloud.com", SetupServiceURL: "https://fixture-setup.icloud.com",
			}})
			if err != nil {
				t.Fatal(err)
			}
			var persisted []byte
			oldReads, renewals, newReads, saves := 0, 0, 0, 0
			sdk, err := icloud.New(icloud.WithHTTPTransport(appleTransport{base: appleFixtureTransport(func(r *http.Request) (*http.Response, error) {
				header := http.Header{"Content-Type": {"application/json"}}
				status, body := http.StatusOK, roster
				switch r.URL.Host {
				case "fixture-find.icloud.com":
					oldReads++
					if !tc.warm || oldReads != 1 {
						status, body = http.StatusUnauthorized, "{}"
					}
				case "fixture-setup.icloud.com":
					renewals++
					if renewals != 1 || !strings.HasSuffix(r.URL.Path, "/accountLogin") {
						t.Fatal("recovery repeated authentication")
					}
					body = `{"hsaTrustedBrowser":true,"dsInfo":{"dsid":"fixture-owner"},"webservices":{"findme":{"url":"https://renewed-find.icloud.com"}}}`
					header.Set("X-Apple-Session-Token", "fixture-current")
					header.Set("X-Apple-TwoSV-Trust-Token", "fixture-current-trust")
					header.Add("Set-Cookie", "fixture_current=scope; Domain=icloud.com; Path=/; Secure; Max-Age=3600")
				case "renewed-find.icloud.com":
					newReads++
					cookie, err := r.Cookie("fixture_current")
					if len(persisted) == 0 || err != nil || cookie.Value != "scope" {
						t.Fatal("the device service was read before saving the qualified replacement session")
					}
					if newReads == 1 {
						status, body = http.StatusServiceUnavailable, "{}"
					}
				default:
					t.Fatal("unexpected Apple service")
				}
				return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}))
			if err != nil {
				t.Fatal(err)
			}
			apple := &Apple{sdk: sdk}
			save := func(credential []byte) error {
				saves++
				if tc.writeFail {
					return errors.New("fixture write unavailable")
				}
				persisted = credential
				return nil
			}
			var session Session
			if tc.warm {
				original, openErr := apple.Open(t.Context(), accountID, oldCredentials, save)
				if openErr != nil {
					t.Fatal(openErr)
				}
				defer original.Close()
				if _, err = original.Refresh(t.Context()); !errors.Is(err, ErrSignIn) {
					t.Fatalf("expired foreground session error = %v", err)
				}
				session, err = original.(*appleSession).Resume(t.Context(), save)
			} else {
				session, err = apple.Open(t.Context(), accountID, oldCredentials, save)
			}
			var failure *AppleRefreshFailure
			if session != nil || !errors.Is(err, ErrUnavailable) || !errors.As(err, &failure) || saves != 1 {
				t.Fatalf("renewed device service or credential write error = %v", err)
			}
			if tc.writeFail {
				if failure.Stage != "saved_session_write" || newReads != 0 || len(persisted) != 0 {
					t.Fatal("a failed credential write opened the renewed Find My service")
				}
				return
			}
			var saved appleCredentials
			if failure.Stage != "open_renewed" || failure.Status != http.StatusServiceUnavailable ||
				json.Unmarshal(persisted, &saved) != nil || saved.SessionToken == nil || *saved.SessionToken != "fixture-current" ||
				saved.AccountID != owner || saved.TrustToken != "fixture-current-trust" || newReads != 1 {
				t.Fatal("the transient device service failure lost the qualified renewal")
			}
			session, err = apple.Open(t.Context(), accountID, persisted, save)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			devices, err := session.Devices()
			if err != nil || len(devices) != 1 || devices[0].ID != "fixture-phone" || newReads != 2 || renewals != 1 || saves != 1 {
				t.Fatalf("next attempt could not use the saved renewal directly: %v", err)
			}
		})
	}
}
