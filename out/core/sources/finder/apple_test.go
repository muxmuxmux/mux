package finder

import (
	"context"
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

type appleFixtureTransport func(*http.Request) (*http.Response, error)

func (transport appleFixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

type appleVerificationFixture struct {
	icloud.Client
	result       icloud.NativeAuthResult
	challenges   int
	challengeErr error
	smsRequests  int
	smsPhoneID   int
	smsConfirmed bool
	newChallenge *icloud.NativeAuthChallenge
}

func (f *appleVerificationFixture) Authenticate(context.Context, icloud.AuthenticateRequest) (*icloud.NativeAuthResult, error) {
	result := f.result
	return &result, nil
}

func (f *appleVerificationFixture) GetAuthenticationChallenge(_ context.Context, request icloud.NativeAuthRequest) (*icloud.NativeAuthResult, error) {
	f.challenges++
	if f.challengeErr != nil {
		return nil, f.challengeErr
	}
	state := request.State
	if f.newChallenge != nil {
		state.Challenge = *f.newChallenge
	}
	return &icloud.NativeAuthResult{State: state}, nil
}

func TestAppleFindMySignInFailureKeepsOnlySafeDiagnostics(t *testing.T) {
	const privateFixture = "private-fixture-response-and-cookie"
	for _, test := range []struct {
		status int
		kind   string
	}{
		{http.StatusUnauthorized, "unauthorized"},
		{http.StatusForbidden, "forbidden"},
		{http.StatusTooManyRequests, "rate-limited"},
		{http.StatusServiceUnavailable, "unavailable"},
	} {
		t.Run(test.kind, func(t *testing.T) {
			calls := 0
			sdk, err := icloud.New(icloud.WithHTTPTransport(appleFixtureTransport(func(*http.Request) (*http.Response, error) {
				calls++
				return &http.Response{
					StatusCode: test.status,
					Header:     http.Header{"Set-Cookie": {"fixture=" + privateFixture}},
					Body:       io.NopCloser(strings.NewReader(privateFixture)),
				}, nil
			})))
			if err != nil {
				t.Fatal(err)
			}
			apple := &Apple{sdk: sdk}
			proof, challenge, err := apple.Authenticate(t.Context(), "apple@example.com", "fixture-password")
			var failure *AppleSignInFailure
			if proof != nil || challenge != nil || !errors.As(err, &failure) || calls != 1 {
				t.Fatalf("expected a classified initial sign-in failure without retry, got %v (%d calls)", err, calls)
			}
			if failure.Stage != "password" || failure.SDKOperation != "Authenticate" ||
				failure.Kind != test.kind || failure.Status != test.status {
				t.Fatalf("wrong diagnostic: %s %s %s %d", failure.Stage, failure.SDKOperation, failure.Kind, failure.Status)
			}
			var raw *icloud.ClientError
			if errors.As(err, &raw) || strings.Contains(err.Error(), privateFixture) {
				t.Fatal("classified failure retained private SDK response data")
			}
		})
	}
}

func TestAppleFindMyFetchesMissingVerificationChallengeAndClassifiesItsFailure(t *testing.T) {
	fixture := &appleVerificationFixture{
		result:       icloud.NativeAuthResult{RequiresTwoFactor: true},
		challengeErr: context.DeadlineExceeded,
	}
	apple := &Apple{sdk: fixture}
	proof, challenge, err := apple.Authenticate(t.Context(), "apple@example.com", "fixture-password")
	var failure *AppleSignInFailure
	if proof != nil || challenge != nil || fixture.challenges != 1 || !errors.As(err, &failure) ||
		failure.Stage != "challenge" || failure.SDKOperation != "GetAuthenticationChallenge" ||
		failure.Kind != "timeout" || failure.Status != 0 {
		t.Fatalf("expected a single challenge fetch with separate diagnostics, got %v (%d reads)", err, fixture.challenges)
	}
}

func (f *appleVerificationFixture) UseExistingTrustedDeviceCode(_ context.Context, request icloud.NativeAuthRequest) (*icloud.NativeAuthResult, error) {
	state := request.State
	state.DeliveryMethod = icloud.TwoFactorDeliveryTrustedDevice
	return &icloud.NativeAuthResult{State: state}, nil
}

func (f *appleVerificationFixture) RequestTwoFactorCode(_ context.Context, request icloud.RequestTwoFactorCodeRequest) (*icloud.NativeAuthResult, error) {
	f.smsRequests++
	var err error
	f.smsPhoneID, err = request.PhoneNumberID.AsTrustedPhoneNumberID0()
	if err != nil {
		return nil, err
	}
	state := request.State
	state.DeliveryMethod = icloud.TwoFactorDeliverySMS
	state.CodeRequested = f.smsConfirmed
	return &icloud.NativeAuthResult{Success: true, State: state}, nil
}

func (f *appleVerificationFixture) VerifyTwoFactorCode(_ context.Context, request icloud.VerifyTwoFactorCodeRequest) (*icloud.NativeAuthResult, error) {
	expected := icloud.TwoFactorDeliveryTrustedDevice
	if f.smsConfirmed {
		expected = icloud.TwoFactorDeliverySMS
	}
	if request.State.DeliveryMethod != expected || request.Auth.AccountID != "fixture-owner" {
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
	if !challenge.AwaitingCode() || challenge.Prompt().TextCodeRequested || fixture.smsRequests != 0 {
		t.Fatal("trusted-device verification implied text delivery")
	}
	if proof, err = apple.Verify(t.Context(), challenge, "000000"); err == nil || proof != nil {
		t.Fatal("a rejected verification code produced a session")
	}
	proof, err = apple.Verify(t.Context(), challenge, "123456")
	if err != nil || proof == nil || proof.AccountID != AccountID(AppleNetwork, "fixture-owner") || len(proof.Credentials) == 0 {
		t.Fatalf("accepted verification did not produce the exact account session: %v", err)
	}
}

func appleSMSFixture(t *testing.T, confirmed bool) *appleVerificationFixture {
	t.Helper()
	phones := []icloud.TrustedPhoneNumber{
		{Number: "+1 613 555 0101", PushMode: "sms"},
		{Number: "+1 613 555 0102", PushMode: "sms"},
		{Number: "+1 613 555 0103", PushMode: "voice"},
	}
	for i := range phones {
		if err := phones[i].ID.FromTrustedPhoneNumberID0(i + 41); err != nil {
			t.Fatal(err)
		}
	}
	return &appleVerificationFixture{smsConfirmed: confirmed, result: icloud.NativeAuthResult{
		RequiresTwoFactor: true, RequiresTwoStep: true,
		State: icloud.NativeAuthState{RequiresMFA: true, AccountName: "apple@example.com",
			Auth:      icloud.AuthContext{AccountID: "fixture-owner", FindMyServiceURL: "https://fixture.icloud.com"},
			Challenge: icloud.NativeAuthChallenge{PhoneNumbers: phones}},
	}}
}

func TestAppleFindMyRequestsTextOnlyForSelectedTrustedPhone(t *testing.T) {
	fixture := appleSMSFixture(t, true)
	apple := &Apple{sdk: fixture}
	proof, challenge, err := apple.Authenticate(t.Context(), "apple@example.com", "fixture-password")
	if err != nil || proof != nil || challenge == nil || challenge.AwaitingCode() || fixture.smsRequests != 0 {
		t.Fatalf("Apple SMS should wait for a choice: %v", err)
	}
	options := challenge.Prompt().Options
	if len(options) != 2 || !strings.HasSuffix(options[0], "0101") || !strings.HasSuffix(options[1], "0102") ||
		strings.Contains(strings.Join(options, " "), "613") {
		t.Fatalf("unexpected masked phone options: %v", options)
	}
	if err := apple.SelectVerification(t.Context(), challenge, "unknown phone"); err == nil || fixture.smsRequests != 0 {
		t.Fatal("an unoffered phone could request a code")
	}
	if err := apple.SelectVerification(t.Context(), challenge, options[1]); err != nil ||
		fixture.smsRequests != 1 || fixture.smsPhoneID != 42 || !challenge.Prompt().TextCodeRequested {
		t.Fatalf("selected phone did not request exactly one Apple SMS: %v", err)
	}
	if err := apple.SelectVerification(t.Context(), challenge, options[0]); err == nil || fixture.smsRequests != 1 {
		t.Fatal("a second choice requested another SMS")
	}
	proof, err = apple.Verify(t.Context(), challenge, "123456")
	if err != nil || proof == nil || proof.AccountID != AccountID(AppleNetwork, "fixture-owner") {
		t.Fatalf("the SMS verification did not return the exact verified account: %v", err)
	}
}

func TestAppleFindMyDoesNotConfirmOrRepeatUnconfirmedText(t *testing.T) {
	fixture := appleSMSFixture(t, false)
	apple := &Apple{sdk: fixture}
	_, challenge, err := apple.Authenticate(t.Context(), "apple@example.com", "fixture-password")
	if err != nil || challenge == nil {
		t.Fatalf("missing Apple challenge: %v", err)
	}
	phone := challenge.Prompt().Options[0]
	if err := apple.SelectVerification(t.Context(), challenge, phone); err == nil || challenge.AwaitingCode() || fixture.smsRequests != 1 {
		t.Fatal("SMS needed explicit delivery confirmation from Apple")
	}
	if err := apple.SelectVerification(t.Context(), challenge, phone); err == nil || fixture.smsRequests != 1 {
		t.Fatal("an unconfirmed SMS request was repeated")
	}
}

func TestAppleFindMyVerificationWithoutUsableRouteDirectsToApple(t *testing.T) {
	for _, challenge := range []icloud.NativeAuthChallenge{
		{}, // Apple did not offer a trusted device or a text.
		{SecurityKeyNames: []string{"Fixture key"}, HasTrustedDevices: true},
	} {
		fixture := appleSMSFixture(t, true)
		fixture.result.State.Challenge = challenge
		apple := &Apple{sdk: fixture}
		proof, pending, err := apple.Authenticate(t.Context(), "apple@example.com", "fixture-password")
		if err == nil || !strings.Contains(err.Error(), "icloud.com/find") || proof != nil || pending != nil || fixture.smsRequests != 0 {
			t.Fatalf("unsupported verification should direct the user to Apple: %v", err)
		}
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
		output := `{"content":[{"id":"fixture-phone","name":"Example phone","fmlyShare":false,"deviceStatus":"offline","features":{"SND":true,"LOC":true},"location":{"latitude":45.4,"longitude":-75.6,"timeStamp":1790000000000}},{"id":"fixture-shared-phone","name":"Shared phone","fmlyShare":true,"features":{"SND":true}}],"serverContext":{"token":"fixture-context"}}`
		if requests == 1 {
			var payload struct {
				ClientContext struct{ Fmly bool }
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || !payload.ClientContext.Fmly {
				t.Fatalf("family roster was not requested: %v", err)
			}
		} else if requests == 2 {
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
	if _, err = apple.Open(t.Context(), AccountID(AppleNetwork, "other-owner"), raw, nil); !errors.Is(err, ErrSignIn) || requests != 0 {
		t.Fatalf("mismatched account used provider credentials: %v, %d requests", err, requests)
	}
	session, err := apple.Open(t.Context(), AccountID(AppleNetwork, "fixture-owner"), raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	devices, err := session.Devices()
	if err != nil || len(devices) != 2 || !devices[0].CanPlaySound || !devices[0].AccountOwned || devices[0].Name != "Example phone" ||
		devices[0].Status != "offline" || devices[0].Position == nil || devices[0].LastSeen.UnixMilli() != 1790000000000 ||
		!devices[1].FamilyShared || devices[1].AccountOwned || devices[1].CanPlaySound || devices[1].Position != nil {
		t.Fatalf("Apple device projection: %+v, %v", devices, err)
	}
	if err = session.PlaySound(t.Context(), "unknown-device"); err == nil || requests != 1 {
		t.Fatalf("unknown device caused a command: %v, %d requests", err, requests)
	}
	if err = session.PlaySound(t.Context(), devices[1].ID); !errors.Is(err, ErrSoundUnavailable) || requests != 1 {
		t.Fatalf("shared device caused a command: %v, %d requests", err, requests)
	}
	if err = session.PlaySound(t.Context(), devices[0].ID); err != nil || requests != 2 {
		t.Fatalf("Play Sound requests: %d, %v", requests, err)
	}
}

func TestAppleFindMyFamilyPositionIsIndependentOfDeviceReachability(t *testing.T) {
	lat, lng, ts := 45.0, -75.0, int64(1790000000000)
	yes, no := true, false
	position := icloud.FindMyLocation{Latitude: &lat, Longitude: &lng, TimeStamp: &ts}
	for _, test := range []struct {
		name          string
		old, finished *bool
		timestamp     *int64
		want          bool
	}{
		{"current", &no, &yes, &ts, true},
		{"stale", &yes, &yes, &ts, false},
		{"flags omitted", nil, nil, &ts, true},
		{"still locating", &no, &no, &ts, false},
		{"undated", &no, &yes, nil, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			report := position
			report.IsOld, report.LocationFinished, report.TimeStamp = test.old, test.finished, test.timestamp
			got := appleDevice(&icloud.FindMyDeviceDescription{
				Device: icloud.FindMyDevice{Location: nullable.NewNullableWithValue(report), FmlyShare: &yes},
				Status: icloud.FindMyDeviceStatus{DeviceStatus: nullable.NewNullableWithValue("offline")},
			})
			if got.Status != "offline" || !got.FamilyShared || got.Position == nil || got.Position.Current != test.want {
				t.Fatalf("position = %+v, want current = %t", got.Position, test.want)
			}
		})
	}
}

func TestAppleFindMyDeviceTypeUsesProviderMetadata(t *testing.T) {
	model, laptop, genericMac, mini := "iPhone14,3", "MacBookPro17,1", "Mac19,1", "Mac mini"
	for _, tc := range []struct {
		label, reported string
		model           *string
		want            string
	}{
		{"Alice's mobile", "Unknown", &model, "iPhone"},
		{"Alice's iPhone", "Unknown", nil, "Unknown"},
		{"Alice's iPhone", "iPad", &model, "iPad"},
		{"Work computer", "Mac", &laptop, "MacBook"},
		{"Family computer", "iMac", &genericMac, "iMac"},
		{"The other computer", "Mac", &mini, "Mac mini"},
		{"MacBook in device name", "Mac", nil, "Mac"},
	} {
		got := appleDevice(&icloud.FindMyDeviceDescription{Name: tc.label, DeviceType: tc.reported,
			Device: icloud.FindMyDevice{RawDeviceModel: tc.model}})
		if got.DeviceType != tc.want || got.Name != tc.label {
			t.Fatalf("device class = %q, want %q", got.DeviceType, tc.want)
		}
	}
}

func TestAppleFindMyDisabledLocationIsDistinctFromAMissingPoint(t *testing.T) {
	description := &icloud.FindMyDeviceDescription{ModelName: "Example laptop"}
	if device := appleDevice(description); device.LocationDisabled || device.ModelName != "Example laptop" {
		t.Fatalf("a missing point is not explicit withdrawal: %+v", device)
	}
	disabled := false
	description.Device.LocationEnabled = &disabled
	if device := appleDevice(description); !device.LocationDisabled || device.Position != nil {
		t.Fatalf("the provider disabled location: %+v", device)
	}
}

func TestAppleFindMyOwnershipNeedsExplicitNonFamilyFlag(t *testing.T) {
	own, shared := false, true
	for _, flag := range []*bool{nil, &own, &shared} {
		device := appleDevice(&icloud.FindMyDeviceDescription{Device: icloud.FindMyDevice{FmlyShare: flag}})
		if device.AccountOwned != (flag == &own) || device.FamilyShared != (flag == &shared) {
			t.Fatal("only a positive non-family indication should establish account ownership")
		}
	}
}

func TestAppleFindMyConflictingRosterSurvivesSDKDeduplication(t *testing.T) {
	for _, ordering := range []struct {
		name     string
		first    bool
		disabled bool
	}{
		{"owned then shared", false, false},
		{"shared then owned", true, false},
		{"owned disable then shared point", false, true},
		{"shared point then owned disable", true, true},
	} {
		t.Run(ordering.name, func(t *testing.T) {
			const row = `{"id":"fixture-laptop","name":"Laptop","fmlyShare":%t,"features":{"SND":true}%s}`
			const result = `{"content":[%s],"serverContext":{"token":"fixture-context"}}`
			const location = `,"location":{"latitude":40,"longitude":-70,"timeStamp":1700000000000,"isOld":false}`
			owned := fmt.Sprintf(row, false, "")
			if ordering.disabled {
				owned = fmt.Sprintf(row, false, `,"locationEnabled":false`)
			}
			first, second := owned, fmt.Sprintf(row, true, location)
			if ordering.first {
				first, second = second, first
			}
			responses := []string{
				fmt.Sprintf(result, first+","+second),
				fmt.Sprintf(result, ""),
				fmt.Sprintf(result, fmt.Sprintf(row, false, "")),
			}
			requests := 0
			sdk, err := icloud.New(icloud.WithHTTPTransport(appleTransport{base: appleFixtureTransport(func(r *http.Request) (*http.Response, error) {
				if requests >= len(responses) || !strings.HasSuffix(r.URL.Path, "Client") {
					t.Fatal("unexpected request outside the fixed roster replay")
				}
				body := responses[requests]
				requests++
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
					Body: io.NopCloser(strings.NewReader(body))}, nil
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
			session, err := apple.Open(t.Context(), AccountID(AppleNetwork, "fixture-owner"), raw, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			assertAmbiguous := func(devices []Device, err error) {
				t.Helper()
				if err != nil || len(devices) != 1 || !devices[0].Duplicate || devices[0].AccountOwned ||
					devices[0].FamilyShared || devices[0].CanPlaySound {
					t.Fatalf("the duplicate SDK row did not keep ownership and sound unverified: %v", err)
				}
				if ordering.disabled {
					if !devices[0].LocationDisabled || devices[0].Position != nil {
						t.Fatal("explicit disable in a duplicate did not withdraw its point")
					}
				} else if p := devices[0].Position; p == nil || p.Lat != 40 || p.Lng != -70 {
					t.Fatal("the SDK's duplicate fold discarded the exact shared row's location")
				}
			}
			assertAmbiguous(session.Devices())
			if err := session.PlaySound(t.Context(), "fixture-laptop"); !errors.Is(err, ErrSoundUnavailable) || requests != 1 {
				t.Fatalf("ambiguous device reached Play Sound: %v", err)
			}
			// The SDK retains cached devices in a partial response, so missing rows can't resolve ambiguity.
			assertAmbiguous(session.Refresh(t.Context()))
			devices, err := session.Refresh(t.Context())
			if err != nil || len(devices) != 1 || devices[0].Duplicate || !devices[0].AccountOwned || !devices[0].CanPlaySound {
				t.Fatalf("a fresh unambiguous observation did not clear the earlier conflict: %v", err)
			}
		})
	}
}

func TestAppleFindMyRosterCaptureUsesOnlyExactServiceOperation(t *testing.T) {
	const body = `{"content":[{"id":"fixture-laptop","fmlyShare":true},{"id":"fixture-laptop","fmlyShare":false}]}`
	for _, test := range []struct {
		method, target string
		want           bool
	}{
		{http.MethodPost, "https://fixture.icloud.com/fmipservice/client/web/initClient", true},
		{http.MethodPost, "https://fixture.icloud.com/fmipservice/client/web/refreshClient", true},
		{http.MethodGet, "https://fixture.icloud.com/fmipservice/client/web/initClient", false},
		{http.MethodPost, "http://fixture.icloud.com/fmipservice/client/web/initClient", false},
		{http.MethodPost, "https://fixture.icloud.com:444/fmipservice/client/web/initClient", false},
		{http.MethodPost, "https://another.icloud.com/fmipservice/client/web/refreshClient", false},
		{http.MethodPost, "https://fixture.icloud.com/appleauth/auth", false},
		{http.MethodPost, "https://fixture.icloud.com/fmipservice/client/web/playSound", false},
	} {
		req, err := http.NewRequestWithContext(t.Context(), test.method, test.target, nil)
		if err != nil {
			t.Fatal(err)
		}
		response := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}
		capture := appleRosterCapture{host: "fixture.icloud.com"}
		if err := capture.observeResponse(req, response); err != nil {
			t.Fatal(err)
		}
		forwarded, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err != nil || string(forwarded) != body || capture.seen["fixture-laptop"].conflicting != test.want {
			t.Fatal("capture scope or unmodified response forwarding failed")
		}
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
