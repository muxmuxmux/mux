package finder

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/portpowered/go-icloud/pkg/dependencies/webtransport"
	"github.com/portpowered/go-icloud/pkg/icloud"
)

const AppleNetwork = "applefindmy"

type Apple struct {
	sdk              icloud.Client
	openDevicePrompt func(context.Context, icloud.OpenNativeBridgeSessionRequest) (appleDevicePromptSession, error)
}

func NewApple() (*Apple, error) {
	sdk, err := icloud.New(icloud.WithHTTPTransport(appleTransport{base: http.DefaultTransport}))
	if err != nil {
		return nil, ErrUnavailable
	}
	return &Apple{sdk: sdk, openDevicePrompt: func(ctx context.Context, request icloud.OpenNativeBridgeSessionRequest) (appleDevicePromptSession, error) {
		session, err := sdk.OpenNativeBridgeSession(ctx, request, icloud.WithNativeBridgeDial(dialAppleDevicePrompt))
		if session == nil {
			return nil, err
		}
		return session, err
	}}, nil
}

type AppleChallenge struct {
	state          icloud.NativeAuthState
	options        []appleVerificationOption
	optionRevision uint64
	selected       *appleVerificationOption
	smsAttempted   bool
	devicePrompt   *appleDevicePrompt
	promptAsked    bool
}

type appleVerificationOption struct {
	label string
	phone *icloud.TrustedPhoneNumberID
}

const appleTrustedDeviceOption = "Use a code from a trusted Apple device"

// AppleVerificationPrompt is the part of a verification challenge the sign-in form can show.
type AppleVerificationPrompt struct {
	Options                      []string
	OptionRevision               uint64
	TextCodeRequested            bool
	TrustedDevicePromptRequested bool
}

func (c *AppleChallenge) Prompt() *AppleVerificationPrompt {
	if c == nil {
		return nil
	}
	if c.AwaitingCode() {
		return &AppleVerificationPrompt{
			TextCodeRequested: c.selected.phone != nil, TrustedDevicePromptRequested: c.devicePrompt != nil,
		}
	}
	if len(c.options) == 0 {
		return nil
	}
	prompt := &AppleVerificationPrompt{Options: make([]string, len(c.options)), OptionRevision: c.optionRevision}
	for i, option := range c.options {
		prompt.Options[i] = option.label
	}
	return prompt
}

func (c *AppleChallenge) AwaitingCode() bool { return c.selected != nil }

func (c *AppleChallenge) setChallengeState(state icloud.NativeAuthState) {
	c.state = state
	c.options = appleVerificationOptions(state.Challenge)
	c.optionRevision++
}

// Authenticate starts the SDK's ordinary Apple sign-in without accepting terms or enrolling a
// key. Mux holds an incomplete challenge only in the existing login session.
func (a *Apple) Authenticate(ctx context.Context, name, password string) (*Verification, *AppleChallenge, error) {
	result, err := a.sdk.Authenticate(ctx, icloud.AuthenticateRequest{
		AccountName: name, Password: password, PauseTwoFactor: true,
	})
	if err != nil {
		return nil, nil, appleSignInFailure("password", "Authenticate", err)
	}
	if !result.State.RequiresMFA && !result.RequiresTwoFactor && !result.RequiresTwoStep {
		proof, err := appleProof(result)
		return proof, nil, err
	}
	// The SDK also sets RequiresTwoStep for modern two-factor challenges. Only the legacy
	// challenge lacks RequiresTwoFactor.
	if result.RequiresTwoStep && !result.RequiresTwoFactor {
		return nil, nil, errors.New("Apple requires legacy two-step verification. Open icloud.com/find in your browser to sign in.")
	}
	// ProviderData is present only after the SDK has decoded an Apple challenge. Reuse
	// that result from this sign-in and fetch the challenge when the SDK hasn't read it.
	if len(result.State.Challenge.ProviderData) == 0 {
		result, err = a.sdk.GetAuthenticationChallenge(ctx, icloud.NativeAuthRequest{
			Auth: result.State.Auth, State: result.State,
		})
		if err != nil {
			return nil, nil, appleSignInFailure("challenge", "GetAuthenticationChallenge", err)
		}
	}
	challenge := result.State.Challenge
	if challenge.SecurityKeyChallenge != nil || len(challenge.SecurityKeyNames) > 0 {
		return nil, nil, errors.New("Apple requires a security key. Open icloud.com/find in your browser to sign in with it.")
	}
	pending := &AppleChallenge{state: result.State, options: appleVerificationOptions(challenge)}
	if len(pending.options) == 0 {
		return nil, nil, errors.New("Apple did not offer a verification method Mux can use. Open icloud.com/find in your browser to sign in.")
	}
	if len(pending.options) == 1 && challenge.HasTrustedDevices {
		if err := a.SelectVerification(ctx, pending, appleTrustedDeviceOption); err != nil {
			return nil, nil, err
		}
	}
	return nil, pending, nil
}

func appleVerificationOptions(challenge icloud.NativeAuthChallenge) []appleVerificationOption {
	if challenge.SecurityKeyChallenge != nil || len(challenge.SecurityKeyNames) > 0 {
		return nil
	}
	var options []appleVerificationOption
	if challenge.HasTrustedDevices {
		options = append(options, appleVerificationOption{label: appleTrustedDeviceOption})
	}
	if offersAppleDevicePrompt(challenge) {
		options = append(options, appleVerificationOption{label: AppleTrustedDevicePromptOption})
	}
	if challenge.Mode != "" && challenge.Mode != "sms" {
		return options
	}
	for i := range challenge.PhoneNumbers {
		phone := &challenge.PhoneNumbers[i]
		if phone.PushMode != "sms" && !(phone.PushMode == "" && challenge.Mode == "sms") {
			continue
		}
		if identifier, err := json.Marshal(phone.ID); err != nil || string(identifier) == "null" || string(identifier) == `""` {
			continue
		}
		label := fmt.Sprintf("Text a code to trusted phone %d", i+1)
		digits := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, phone.Number)
		if len(digits) >= 2 {
			label += " ending in " + digits[max(0, len(digits)-4):]
		}
		options = append(options, appleVerificationOption{label: label, phone: &phone.ID})
	}
	return options
}

func (a *Apple) SelectVerification(ctx context.Context, challenge *AppleChallenge, label string) error {
	if challenge.AwaitingCode() {
		return errors.New("Enter the verification code to continue.")
	}
	for i := range challenge.options {
		option := &challenge.options[i]
		if option.label != label {
			continue
		}
		if option.label == AppleTrustedDevicePromptOption {
			return ErrUnavailable
		}
		if err := a.selectAppleVerification(ctx, challenge, option); err != nil {
			return err
		}
		challenge.selected = option
		return nil
	}
	return errors.New("Choose a verification method Apple offered.")
}

func (a *Apple) selectAppleVerification(ctx context.Context, challenge *AppleChallenge, option *appleVerificationOption) error {
	state := challenge.state
	if option.phone == nil {
		result, err := a.sdk.UseExistingTrustedDeviceCode(ctx, icloud.NativeAuthRequest{Auth: state.Auth, State: state})
		if err != nil {
			return appleSignInFailure("method", "UseExistingTrustedDeviceCode", err)
		}
		if result.State.DeliveryMethod != icloud.TwoFactorDeliveryTrustedDevice {
			return ErrUnavailable
		}
		challenge.state = result.State
		return nil
	}
	if challenge.smsAttempted {
		return errors.New("A text was already requested for this sign-in. Check your messages or restart sign-in to request another code.")
	}
	phone, err := json.Marshal(option.phone)
	if err != nil {
		return ErrUnavailable
	}
	challenge.smsAttempted = true
	ctx = context.WithValue(ctx, appleSMSPermissionKey{}, &appleSMSPermission{phone: phone})
	result, err := a.sdk.RequestTwoFactorCode(ctx, icloud.RequestTwoFactorCodeRequest{
		Auth: state.Auth, State: state, PhoneNumberID: option.phone,
	})
	if err != nil {
		err = appleFailure(err)
		if errors.Is(err, ErrUnavailable) {
			return errors.New("Mux couldn’t confirm that Apple sent a text. Check your messages or restart sign-in.")
		}
		return err
	}
	if !result.Success || !result.State.CodeRequested || result.State.DeliveryMethod != icloud.TwoFactorDeliverySMS {
		return errors.New("Apple didn’t confirm a text request. Open icloud.com/find in your browser for other verification options.")
	}
	challenge.state = result.State
	return nil
}

func (a *Apple) Verify(ctx context.Context, challenge *AppleChallenge, code string) (*Verification, error) {
	if !challenge.AwaitingCode() {
		return nil, errors.New("Choose a verification method before entering a code.")
	}
	if challenge.devicePrompt != nil {
		return a.verifyAppleDevicePrompt(ctx, challenge, code)
	}
	result, err := a.sdk.VerifyTwoFactorCode(ctx, icloud.VerifyTwoFactorCodeRequest{
		Auth: challenge.state.Auth, State: challenge.state, Code: code,
	})
	if err != nil {
		return nil, appleFailure(err)
	}
	challenge.state = result.State
	return appleVerificationProof(result)
}

func appleVerificationProof(result *icloud.NativeAuthResult) (*Verification, error) {
	if result == nil || !result.Success || result.State.RequiresMFA || result.RequiresTwoFactor || result.RequiresTwoStep {
		return nil, errors.New("Apple did not accept the verification code. Get a new code and try again.")
	}
	return appleProof(result)
}

func appleProof(result *icloud.NativeAuthResult) (*Verification, error) {
	auth := result.State.Auth
	if !result.Success || result.State.RequiresMFA || auth.AccountID == "" || auth.FindMyServiceURL == "" {
		return nil, errors.New("Apple did not enable Find My Devices for this session. Open Find My directly.")
	}
	credential, err := json.Marshal(appleCredentials{AuthContext: auth, TrustToken: result.State.TrustToken,
		AccountCountryCode: result.State.AccountCountryCode})
	if err != nil {
		return nil, ErrUnavailable
	}
	return &Verification{AccountID: AccountID(AppleNetwork, auth.AccountID), Label: result.State.AccountName, Credentials: credential}, nil
}

func (a *Apple) Open(ctx context.Context, accountID string, encoded []byte, save SaveRenewedSession) (Session, error) {
	var credentials appleCredentials
	if err := json.Unmarshal(encoded, &credentials); err != nil || credentials.AccountID == "" ||
		AccountID(AppleNetwork, credentials.AccountID) != accountID {
		return nil, appleRefreshFailure("saved_session", "OpenFindMySession", ErrSignIn)
	}
	session, err := a.open(ctx, credentials)
	if err == nil {
		return session, nil
	}
	mapped := appleFailure(err)
	if !errors.Is(mapped, ErrSignIn) {
		return nil, appleRefreshFailure("open", "OpenFindMySession", err)
	}
	var updates []icloud.ResponseMetadata
	var failure *icloud.ClientError
	if errors.As(err, &failure) {
		updates = append(failure.PriorResponses(), icloud.ResponseMetadata{
			CookieScopeURL: failure.CookieScopeURL(), StatusCode: failure.StatusCode(), Headers: failure.ResponseHeaders(),
		})
	}
	return a.resume(ctx, credentials, updates, save)
}

func (a *Apple) open(ctx context.Context, credentials appleCredentials) (*appleSession, error) {
	origin, err := appleFindMyOrigin(credentials.FindMyServiceURL)
	if err != nil {
		return nil, err
	}
	capture := appleRosterCapture{host: origin.Hostname()}
	session, err := a.sdk.OpenFindMySession(context.WithValue(ctx, appleRosterKey{}, &capture),
		icloud.OpenFindMySessionRequest{Auth: credentials.AuthContext, IncludeFamily: true},
		icloud.WithFindMyMonitorInterval(0), icloud.WithFindMyFamilyPolling(500*time.Millisecond, 1),
		icloud.WithFindMyScheduler(appleFamilyScheduler{}))
	if err != nil {
		return nil, err
	}
	result := &appleSession{FindMySession: session, rosterHost: capture.host, apple: a, credentials: credentials}
	result.updateRosterEvidence(&capture, true)
	result.rememberSessionResponses(ctx)
	return result, nil
}

func appleFindMyOrigin(service string) (*url.URL, error) {
	origin, err := url.Parse(service)
	if err != nil || !appleServiceURL(origin) {
		return nil, errAppleUntrustedOrigin
	}
	return origin, nil
}

type appleSession struct {
	*icloud.FindMySession
	apple         *Apple
	credentialsMu sync.Mutex
	credentials   appleCredentials
	rosterHost    string
	rosterMu      sync.Mutex
	duplicates    map[string]appleRosterFlags
}

func (s *appleSession) Devices() ([]Device, error) {
	snapshot, err := s.Snapshot()
	if err != nil {
		return nil, appleFailure(err)
	}
	return s.devices(snapshot), nil
}

// LocationsAfterOpen adds the locating request that the SDK's initial roster read omits.
// If the SDK already ran its family follow-up during opening, that request located devices.
func (s *appleSession) LocationsAfterOpen(ctx context.Context) ([]Device, error) {
	snapshot, err := s.Snapshot()
	if err != nil {
		return nil, appleFailure(err)
	}
	server, _ := snapshot.ServerContext.Get()
	if len(s.LastResponses()) > 1 || !webtransport.HasFindMyContext(server) {
		return s.devices(snapshot), nil
	}
	return s.Refresh(context.WithValue(ctx, appleColdLocateKey{}, true))
}

type appleColdLocateKey struct{}
type appleFamilyScheduler struct{}

var errAppleColdLocationChecked = errors.New("initial Find My location check completed")

func (appleFamilyScheduler) Wait(ctx context.Context, request icloud.FindMyWaitRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if request.Kind == icloud.FindMyFamilyPollWait && ctx.Value(appleColdLocateKey{}) == true {
		// Reuse the snapshot that the locating response already updated.
		return errAppleColdLocationChecked
	}
	timer := time.NewTimer(request.Delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s *appleSession) Refresh(ctx context.Context) ([]Device, error) {
	capture := appleRosterCapture{host: s.rosterHost}
	snapshot, err := s.FindMySession.Refresh(context.WithValue(ctx, appleRosterKey{}, &capture), icloud.RefreshFindMyRequest{Locate: true})
	if errors.Is(err, errAppleColdLocationChecked) {
		snapshot, err = s.Snapshot()
	}
	s.updateRosterEvidence(&capture, err == nil)
	if err != nil {
		return nil, appleRefreshFailure("refresh", "RefreshFindMy", err)
	}
	s.rememberSessionResponses(ctx)
	return s.devices(snapshot), nil
}

func (s *appleSession) devices(snapshot *icloud.FindMySnapshot) []Device {
	out := make([]Device, 0, len(snapshot.Devices))
	for _, device := range snapshot.Devices {
		if device.Id == "" {
			continue
		}
		description, err := s.DescribeDevice(icloud.FindMyDeviceDescriptionRequest{DeviceID: device.Id})
		if err == nil {
			evidence := s.duplicateEvidence(device.Id)
			if evidence.locationDisabled {
				disabled := false
				description.Device.LocationEnabled = &disabled
			} else if evidence.location != nil {
				folded, _ := description.Device.Location.Get()
				if !validAppleLocation(&folded) || appleLocationTime(evidence.location) > appleLocationTime(&folded) {
					description.Device.Location.Set(*evidence.location)
				}
			}
			observation := appleDevice(description)
			if evidence.duplicate {
				observation.Duplicate = true
				observation.CanPlaySound = false
			}
			if evidence.conflicting {
				observation.AccountOwned = false
				observation.FamilyShared = false
			}
			out = append(out, observation)
		}
	}
	return out
}

func appleDevice(device *icloud.FindMyDeviceDescription) Device {
	out := Device{ID: device.Device.Id, Name: device.Name, ModelName: device.ModelName, DeviceType: appleDeviceType(device),
		Status: "unknown", CanPlaySound: device.Capabilities.Sound}
	if out.ModelName == "" && device.Device.ModelDisplayName != nil {
		out.ModelName = *device.Device.ModelDisplayName
	}
	if share := device.Device.FmlyShare; share != nil {
		out.FamilyShared = *share
		out.AccountOwned = !*share
		out.CanPlaySound = out.CanPlaySound && !*share
	}
	if out.Name == "" {
		out.Name = out.ModelName
	}
	switch status, _ := device.Status.DeviceStatus.Get(); strings.ToLower(status) {
	case "online":
		out.Status = "online"
	case "offline":
		out.Status = "offline"
	}
	out.LocationDisabled = appleLocationDisabled(device.Device.LocationEnabled, device.Device.Features)
	if out.LocationDisabled {
		return out
	}
	// The SDK's description hides a returned point when features.LOC is absent. The cached
	// device still contains Apple's report for this exact account and device.
	if p, err := device.Device.Location.Get(); err == nil {
		if timestamp := appleLocationTime(&p); timestamp > 0 {
			out.LastSeen = time.UnixMilli(timestamp)
		}
		if validAppleLocation(&p) {
			out.Position = &Position{Lat: *p.Latitude, Lng: *p.Longitude,
				Current: !out.LastSeen.IsZero() && (p.IsOld == nil || !*p.IsOld) &&
					(p.LocationFinished == nil || *p.LocationFinished)}
		}
	}
	return out
}

// Classify only Apple's device metadata. A user-editable device name never supplies a type.
func appleDeviceType(description *icloud.FindMyDeviceDescription) string {
	device := &description.Device
	fromFields := []*string{&description.DeviceType, device.DeviceClass, device.DeviceModel,
		device.RawDeviceModel, device.ModelDisplayName, device.DeviceDisplayName}
	specific := ""
	for _, field := range fromFields {
		if field == nil {
			continue
		}
		kind := appleModelType(strings.ReplaceAll(strings.ToLower(strings.TrimSpace(*field)), " ", ""))
		if specific == "" || specific == "Mac" && (kind == "iMac" || strings.HasPrefix(kind, "Mac")) {
			specific = kind
		}
	}
	if specific != "" {
		return specific
	}
	if device.IsMac != nil && *device.IsMac {
		return "Mac"
	}
	return description.DeviceType
}

func appleModelType(model string) string {
	switch {
	case strings.HasPrefix(model, "iphone"):
		return "iPhone"
	case strings.HasPrefix(model, "ipad"):
		return "iPad"
	case strings.HasPrefix(model, "airpods"):
		return "AirPods"
	case strings.HasPrefix(model, "macbook"):
		return "MacBook"
	case strings.HasPrefix(model, "imac"):
		return "iMac"
	case strings.HasPrefix(model, "macmini"):
		return "Mac mini"
	case strings.HasPrefix(model, "macstudio"):
		return "Mac Studio"
	case strings.HasPrefix(model, "macpro"):
		return "Mac Pro"
	case strings.HasPrefix(model, "macdesktop"):
		return "Mac desktop"
	case strings.HasPrefix(model, "mac"):
		return "Mac"
	case strings.HasPrefix(model, "applewatch") || strings.HasPrefix(model, "watch"):
		return "Watch"
	default:
		return ""
	}
}

func appleLocationDisabled(enabled *bool, features *icloud.FindMyFeatures) bool {
	return enabled != nil && !*enabled || features != nil && features.LOC != nil && !*features.LOC
}

func validAppleLocation(p *icloud.FindMyLocation) bool {
	return p != nil && p.Latitude != nil && p.Longitude != nil &&
		math.Abs(*p.Latitude) <= 90 && math.Abs(*p.Longitude) <= 180
}

func appleLocationTime(p *icloud.FindMyLocation) int64 {
	if p == nil || p.TimeStamp == nil || *p.TimeStamp < 0 {
		return 0
	}
	return *p.TimeStamp
}

func (s *appleSession) Credentials() ([]byte, error) {
	return json.Marshal(s.savedCredentials())
}

func (s *appleSession) PlaySound(ctx context.Context, deviceID string) error {
	if s.duplicateEvidence(deviceID).duplicate {
		return ErrSoundUnavailable
	}
	device, err := s.DescribeDevice(icloud.FindMyDeviceDescriptionRequest{DeviceID: deviceID})
	if err != nil || !appleDevice(device).CanPlaySound {
		return ErrSoundUnavailable
	}
	_, err = s.FindMySession.PlaySound(ctx, icloud.FindMySoundRequest{DeviceID: deviceID})
	return appleFailure(err)
}

func appleFailure(err error) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	var failure *icloud.ClientError
	if errors.As(err, &failure) {
		var deadlines []string
		for _, header := range failure.ResponseHeaders() {
			if strings.EqualFold(header.Name, "Retry-After") {
				deadlines = append(deadlines, header.Value)
			}
		}
		if wait := appleProviderWait(failure.StatusCode(), deadlines); wait != nil {
			return wait
		}
		if failure.StatusCode() == http.StatusUnauthorized || failure.Kind() == icloud.AuthenticationRequired || failure.Kind() == icloud.Unauthorized {
			return ErrSignIn
		}
	}
	return ErrUnavailable
}

func appleProviderWait(status int, deadlines []string) *RetryAfter {
	for _, value := range deadlines {
		if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds >= 0 && seconds <= math.MaxInt64/int64(time.Second) {
			return &RetryAfter{At: time.Now().Add(time.Duration(seconds) * time.Second)}
		}
		if when, err := http.ParseTime(value); err == nil {
			return &RetryAfter{At: when}
		}
	}
	if status == http.StatusTooManyRequests {
		return &RetryAfter{At: time.Now().Add(15 * time.Minute), Fallback: true}
	}
	return nil
}

// The SDK's discovered service origin still has to belong to Apple. Preserve system TLS
// validation and let the request's foreground context cancel the transport.
type appleTransport struct{ base http.RoundTripper }

func (t appleTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if !appleServiceURL(request.URL) {
		return nil, errAppleUntrustedOrigin
	}
	if appleSMSDeliveryRequest(request) && !allowedAppleSMS(request) {
		// The SDK treats a refused send as a pending challenge. Preserve that genuine
		// challenge without sending anything or supplying provider credentials or success.
		return &http.Response{Status: "403 Forbidden", StatusCode: http.StatusForbidden, Body: http.NoBody,
			Header: http.Header{"X-Mux-Local-Policy": {"sms-delivery-requires-selection"}}, Request: request}, nil
	}
	if err := BeforeRefreshRequest(request.Context()); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(request.Context(), 25*time.Second)
	response, err := t.base.RoundTrip(request.Clone(ctx))
	if err != nil {
		cancel()
		return nil, err
	}
	response.Body = &appleBody{Reader: io.LimitReader(response.Body, 4<<20), body: response.Body, cancel: cancel}
	if resume, _ := request.Context().Value(appleSavedSessionResumeKey{}).(bool); resume &&
		response.StatusCode >= http.StatusBadRequest {
		// The SDK falls back after provider errors from cookie validation. A provider
		// wait must terminate the operation before a second HTTP request is issued.
		if wait := appleProviderWait(response.StatusCode, response.Header.Values("Retry-After")); wait != nil {
			_ = response.Body.Close()
			return nil, appleResumeFailure(icloud.RateLimited, response.StatusCode, wait)
		}
	}
	if capture, _ := request.Context().Value(appleRosterKey{}).(*appleRosterCapture); capture != nil {
		if err := capture.observeResponse(request, response); err != nil {
			return nil, err
		}
	}
	return response, nil
}

func appleServiceURL(u *url.URL) bool {
	return u.Scheme == "https" && u.User == nil && appleServiceHost(u.Hostname()) &&
		(u.Port() == "" || u.Port() == "443")
}

func appleServiceHost(host string) bool {
	host = strings.ToLower(host)
	return host == "icloud.com" || host == "apple.com" || host == "icloud.com.cn" ||
		strings.HasSuffix(host, ".icloud.com") || strings.HasSuffix(host, ".apple.com") || strings.HasSuffix(host, ".icloud.com.cn")
}

type appleBody struct {
	io.Reader
	body   io.Closer
	cancel context.CancelFunc
}

func (b *appleBody) Close() error {
	b.cancel()
	return b.body.Close()
}
