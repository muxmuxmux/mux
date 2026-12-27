package finder

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/portpowered/go-icloud/pkg/icloud"
)

const AppleNetwork = "applefindmy"

type Apple struct{ sdk icloud.Client }

func NewApple() (*Apple, error) {
	sdk, err := icloud.New(icloud.WithHTTPTransport(appleTransport{base: http.DefaultTransport}))
	if err != nil {
		return nil, ErrUnavailable
	}
	return &Apple{sdk: sdk}, nil
}

type AppleChallenge struct{ state icloud.NativeAuthState }

// Authenticate starts the SDK's ordinary Apple sign-in without accepting terms or enrolling a
// key. Mux holds an incomplete challenge only in the existing login session.
func (a *Apple) Authenticate(ctx context.Context, name, password string) (*Verification, *AppleChallenge, error) {
	result, err := a.sdk.Authenticate(ctx, icloud.AuthenticateRequest{
		AccountName: name, Password: password, PauseTwoFactor: true,
	})
	if err != nil {
		return nil, nil, appleFailure(err)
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
	result, err = a.sdk.GetAuthenticationChallenge(ctx, icloud.NativeAuthRequest{
		Auth: result.State.Auth, State: result.State,
	})
	if err != nil {
		return nil, nil, appleFailure(err)
	}
	challenge := result.State.Challenge
	if challenge.SecurityKeyChallenge != nil || len(challenge.SecurityKeyNames) > 0 {
		return nil, nil, errors.New("Apple requires a security key. Open icloud.com/find in your browser to sign in with it.")
	}
	if !challenge.HasTrustedDevices {
		return nil, nil, errors.New("Apple did not offer a trusted-device code. Open icloud.com/find in your browser for Apple’s other verification options.")
	}
	result, err = a.sdk.UseExistingTrustedDeviceCode(ctx, icloud.NativeAuthRequest{
		Auth: result.State.Auth, State: result.State,
	})
	if err != nil {
		return nil, nil, appleFailure(err)
	}
	return nil, &AppleChallenge{state: result.State}, nil
}

func (a *Apple) Verify(ctx context.Context, challenge *AppleChallenge, code string) (*Verification, error) {
	result, err := a.sdk.VerifyTwoFactorCode(ctx, icloud.VerifyTwoFactorCodeRequest{
		Auth: challenge.state.Auth, State: challenge.state, Code: code,
	})
	if err != nil {
		return nil, appleFailure(err)
	}
	challenge.state = result.State
	if !result.Success || result.State.RequiresMFA || result.RequiresTwoFactor || result.RequiresTwoStep {
		return nil, errors.New("Apple did not accept the verification code. Get a new code and try again.")
	}
	return appleProof(result)
}

func appleProof(result *icloud.NativeAuthResult) (*Verification, error) {
	auth := result.State.Auth
	if !result.Success || result.State.RequiresMFA || auth.AccountID == "" || auth.FindMyServiceURL == "" {
		return nil, errors.New("Apple did not enable Find My Devices for this session. Open Find My directly.")
	}
	credential, err := json.Marshal(auth)
	if err != nil {
		return nil, ErrUnavailable
	}
	return &Verification{AccountID: AccountID(AppleNetwork, auth.AccountID), Label: result.State.AccountName, Credentials: credential}, nil
}

func (a *Apple) Open(ctx context.Context, accountID string, encoded []byte) (Session, error) {
	var auth icloud.AuthContext
	if err := json.Unmarshal(encoded, &auth); err != nil || auth.AccountID == "" ||
		AccountID(AppleNetwork, auth.AccountID) != accountID {
		return nil, ErrSignIn
	}
	session, err := a.sdk.OpenFindMySession(ctx, icloud.OpenFindMySessionRequest{Auth: auth}, icloud.WithFindMyMonitorInterval(0))
	if err != nil {
		return nil, appleFailure(err)
	}
	return &appleSession{FindMySession: session}, nil
}

type appleSession struct{ *icloud.FindMySession }

func (s *appleSession) Devices() ([]Device, error) {
	snapshot, err := s.Snapshot()
	if err != nil {
		return nil, appleFailure(err)
	}
	return s.devices(snapshot), nil
}

func (s *appleSession) Refresh(ctx context.Context) ([]Device, error) {
	snapshot, err := s.FindMySession.Refresh(ctx, icloud.RefreshFindMyRequest{Locate: true})
	if err != nil {
		return nil, appleFailure(err)
	}
	return s.devices(snapshot), nil
}

func (s *appleSession) devices(snapshot *icloud.FindMySnapshot) []Device {
	out := make([]Device, 0, len(snapshot.Devices))
	for _, device := range snapshot.Devices {
		if device.Id == "" || device.FmlyShare != nil && *device.FmlyShare {
			continue
		}
		description, err := s.DescribeDevice(icloud.FindMyDeviceDescriptionRequest{DeviceID: device.Id})
		if err == nil {
			out = append(out, appleDevice(description))
		}
	}
	return out
}

func appleDevice(device *icloud.FindMyDeviceDescription) Device {
	out := Device{ID: device.Device.Id, Name: device.Name, Status: "unknown", CanPlaySound: device.Capabilities.Sound}
	if out.Name == "" {
		out.Name = device.ModelName
	}
	switch status, _ := device.Status.DeviceStatus.Get(); strings.ToLower(status) {
	case "online":
		out.Status = "online"
	case "offline":
		out.Status = "offline"
	}
	if p, err := device.Location.Get(); err == nil {
		if p.TimeStamp != nil && *p.TimeStamp > 0 {
			out.LastSeen = time.UnixMilli(*p.TimeStamp)
		}
		if p.Latitude != nil && p.Longitude != nil &&
			math.Abs(*p.Latitude) <= 90 && math.Abs(*p.Longitude) <= 180 {
			out.Position = &Position{Lat: *p.Latitude, Lng: *p.Longitude}
		}
	}
	return out
}

func (s *appleSession) Credentials() ([]byte, error) {
	return json.Marshal(s.Authentication())
}

func (s *appleSession) PlaySound(ctx context.Context, deviceID string) error {
	_, err := s.FindMySession.PlaySound(ctx, icloud.FindMySoundRequest{DeviceID: deviceID})
	return appleFailure(err)
}

func appleFailure(err error) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	var failure *icloud.ClientError
	if errors.As(err, &failure) {
		for _, header := range failure.ResponseHeaders() {
			if strings.EqualFold(header.Name, "Retry-After") {
				if seconds, err := strconv.ParseInt(header.Value, 10, 32); err == nil && seconds >= 0 {
					return &RetryAfter{At: time.Now().Add(time.Duration(seconds) * time.Second)}
				}
				if when, err := http.ParseTime(header.Value); err == nil {
					return &RetryAfter{At: when}
				}
			}
		}
		if failure.StatusCode() == http.StatusUnauthorized || failure.Kind() == icloud.AuthenticationRequired || failure.Kind() == icloud.Unauthorized {
			return ErrSignIn
		}
		if failure.StatusCode() == http.StatusTooManyRequests {
			return &RetryAfter{At: time.Now().Add(15 * time.Minute)}
		}
	}
	return ErrUnavailable
}

// The SDK's discovered service origin still has to belong to Apple. Preserve system TLS
// validation and let the request's foreground context cancel the transport.
type appleTransport struct{ base http.RoundTripper }

func (t appleTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	u := request.URL
	host := strings.ToLower(u.Hostname())
	allowed := host == "icloud.com" || host == "apple.com" || host == "icloud.com.cn" ||
		strings.HasSuffix(host, ".icloud.com") || strings.HasSuffix(host, ".apple.com") || strings.HasSuffix(host, ".icloud.com.cn")
	if u.Scheme != "https" || u.User != nil || !allowed || u.Port() != "" && u.Port() != "443" {
		return nil, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(request.Context(), 25*time.Second)
	response, err := t.base.RoundTrip(request.Clone(ctx))
	if err != nil {
		cancel()
		return nil, err
	}
	response.Body = &appleBody{Reader: io.LimitReader(response.Body, 4<<20), body: response.Body, cancel: cancel}
	return response, nil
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
