package finder

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/portpowered/go-icloud/pkg/icloud"
)

type appleDevicePromptFixture struct {
	state         icloud.NativeBridgeSessionState
	closed        chan struct{}
	closeOnce     sync.Once
	verifications int
	beforeVerify  func(context.Context)
}

func (f *appleDevicePromptFixture) State() (*icloud.NativeBridgeSessionState, error) {
	return &f.state, nil
}

func (f *appleDevicePromptFixture) VerifyCode(ctx context.Context, request icloud.VerifyNativeBridgeCodeRequest) (*icloud.NativeAuthResult, error) {
	f.verifications++
	if f.beforeVerify != nil {
		f.beforeVerify(ctx)
	}
	state := f.state.State
	if request.Code != "123456" {
		return &icloud.NativeAuthResult{State: state, RequiresTwoFactor: true}, nil
	}
	state.RequiresMFA = false
	return &icloud.NativeAuthResult{State: state, Success: true, TrustedSession: true}, nil
}

func (f *appleDevicePromptFixture) Close() error {
	f.closeOnce.Do(func() { close(f.closed) })
	return nil
}

type applePromptTestFixture struct {
	apple     *Apple
	challenge *AppleChallenge
	auth      *appleVerificationFixture
	sessions  []*appleDevicePromptFixture
}

func applePromptFixture(t *testing.T) *applePromptTestFixture {
	t.Helper()
	fixture := &applePromptTestFixture{auth: appleSMSFixture(t, false)}
	fixture.auth.result.State.Challenge.HasTrustedDevices = true
	fixture.auth.result.State.Challenge.BridgeBootstrap = []byte("synthetic-provider-challenge")
	fixture.apple = &Apple{sdk: fixture.auth, openDevicePrompt: func(ctx context.Context, req icloud.OpenNativeBridgeSessionRequest) (appleDevicePromptSession, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > appleDevicePromptLifetime || req.Auth.AccountID != "fixture-owner" {
			t.Fatal("Apple prompt was not bound to the verified challenge and a bounded lifetime")
		}
		state := req.State
		state.CodeRequested = true
		state.DeliveryMethod = icloud.TwoFactorDeliveryTrustedDevice
		session := &appleDevicePromptFixture{
			state: icloud.NativeBridgeSessionState{Active: true, State: state}, closed: make(chan struct{}),
		}
		fixture.sessions = append(fixture.sessions, session)
		context.AfterFunc(ctx, func() { _ = session.Close() })
		return session, nil
	}}
	_, challenge, err := fixture.apple.Authenticate(t.Context(), "apple@example.com", "fixture-password")
	if err != nil || challenge == nil || challenge.AwaitingCode() || len(challenge.Prompt().Options) != 4 ||
		challenge.Prompt().Options[1] != AppleTrustedDevicePromptOption || len(fixture.sessions) != 0 || fixture.auth.smsRequests != 0 {
		t.Fatalf("Apple prompt should be offered without requesting delivery: %v", err)
	}
	fixture.challenge = challenge
	return fixture
}

func TestAppleFindMyTrustedPromptRequiresAnotherChoiceAfterRejectedCode(t *testing.T) {
	fixture := applePromptFixture(t)
	apple, challenge := fixture.apple, fixture.challenge
	if err := apple.RequestTrustedDevicePrompt(t.Context(), t.Context(), challenge); err != nil ||
		len(fixture.sessions) != 1 || !challenge.Prompt().TrustedDevicePromptRequested {
		t.Fatalf("explicit choice did not start one Apple prompt: %v", err)
	}
	if proof, err := apple.Verify(t.Context(), challenge, "000000"); err == nil || proof != nil || challenge.AwaitingCode() || len(fixture.sessions) != 1 {
		t.Fatal("wrong code did not end the prompt and return to choice")
	}
	select {
	case <-fixture.sessions[0].closed:
	default:
		t.Fatal("Apple retained a rejected prompt")
	}
	if err := apple.RequestTrustedDevicePrompt(t.Context(), t.Context(), challenge); err != nil ||
		len(fixture.sessions) != 2 || fixture.auth.challenges != 2 {
		t.Fatalf("another explicit choice should fetch a new challenge and open one prompt: %v", err)
	}
	proof, err := apple.Verify(t.Context(), challenge, "123456")
	if err != nil || proof == nil || proof.AccountID != AccountID(AppleNetwork, "fixture-owner") {
		t.Fatalf("Apple did not verify the exact account: %v", err)
	}
}

func TestAppleFindMyTrustedPromptClosesWhenLeavingOrCancelling(t *testing.T) {
	for _, closeLogin := range []bool{false, true} {
		fixture := applePromptFixture(t)
		apple, challenge := fixture.apple, fixture.challenge
		login, cancelLogin := context.WithCancel(t.Context())
		foreground, leave := context.WithCancel(t.Context())
		t.Cleanup(cancelLogin)
		t.Cleanup(leave)
		if err := apple.RequestTrustedDevicePrompt(login, foreground, challenge); err != nil {
			t.Fatal(err)
		}
		if closeLogin {
			cancelLogin()
		} else {
			leave()
		}
		select {
		case <-fixture.sessions[0].closed:
		case <-time.After(time.Second):
			t.Fatal("an ended sign-in or foreground epoch left an Apple prompt open")
		}
		if proof, err := apple.Verify(t.Context(), challenge, "123456"); err == nil || proof != nil || fixture.sessions[0].verifications != 0 {
			t.Fatal("an ended Apple prompt accepted a code")
		}
	}
}

func TestAppleFindMyTrustedPromptExpiryCancelsInFlightVerification(t *testing.T) {
	fixture := applePromptFixture(t)
	owner, expire := context.WithCancelCause(t.Context())
	t.Cleanup(func() { expire(context.Canceled) })
	if err := fixture.apple.RequestTrustedDevicePrompt(owner, t.Context(), fixture.challenge); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	submit, cancel := context.WithDeadline(t.Context(), deadline)
	defer cancel()
	verificationCancelled := false
	fixture.sessions[0].beforeVerify = func(ctx context.Context) {
		if got, ok := ctx.Deadline(); !ok || !got.Equal(deadline) {
			t.Fatalf("SDK verification deadline = %v, want the earlier submit deadline %v", got, deadline)
		}
		// The SDK is already performing work after the user submitted the code.
		expire(context.DeadlineExceeded)
		select {
		case <-ctx.Done():
			verificationCancelled = errors.Is(context.Cause(ctx), context.DeadlineExceeded)
		case <-time.After(time.Second):
		}
	}
	proof, err := fixture.apple.Verify(submit, fixture.challenge, "123456")
	if !verificationCancelled || proof != nil || err == nil || fixture.challenge.AwaitingCode() {
		t.Fatal("expired prompt did not cancel SDK verification and reject its late result")
	}
}

func TestAppleFindMyAlreadyCancelledSubmitDiscardsTrustedPromptChoices(t *testing.T) {
	fixture := applePromptFixture(t)
	if err := fixture.apple.RequestTrustedDevicePrompt(t.Context(), t.Context(), fixture.challenge); err != nil {
		t.Fatal(err)
	}
	submit, cancel := context.WithCancel(t.Context())
	cancel()
	proof, err := fixture.apple.Verify(submit, fixture.challenge, "123456")
	if proof != nil || !errors.Is(err, context.Canceled) || fixture.challenge.Prompt() != nil ||
		fixture.sessions[0].verifications != 0 || fixture.auth.challenges != 1 {
		t.Fatal("an already cancelled submit should discard its choices without calling Apple")
	}
	select {
	case <-fixture.sessions[0].closed:
	default:
		t.Fatal("an already cancelled submit left its Apple prompt open")
	}
}

func TestAppleFindMyNativePromptFailureReplacesStaleTextChoices(t *testing.T) {
	fixture := applePromptFixture(t)
	apple, challenge := fixture.apple, fixture.challenge
	original := challenge.Prompt()
	if err := apple.RequestTrustedDevicePrompt(t.Context(), t.Context(), challenge); err != nil {
		t.Fatal(err)
	}
	phone := fixture.auth.result.State.Challenge.PhoneNumbers[1]
	phone.Number = "+1 613 555 0109"
	fixture.auth.newChallenge = &icloud.NativeAuthChallenge{Mode: "sms", PhoneNumbers: []icloud.TrustedPhoneNumber{phone}}
	if proof, err := apple.Verify(t.Context(), challenge, "000000"); err == nil || proof != nil {
		t.Fatal("Apple accepted an invalid code")
	}
	current := challenge.Prompt()
	if current == nil || current.OptionRevision == original.OptionRevision || len(current.Options) != 1 ||
		current.Options[0] != "Text a code to trusted phone 1 ending in 0109" {
		t.Fatalf("the failed prompt retained stale destination choices: %+v", current)
	}
	if err := apple.SelectVerification(t.Context(), challenge, original.Options[3]); err == nil || fixture.auth.smsRequests != 0 {
		t.Fatal("a retired phone option dispatched a new request")
	}
}

func TestAppleFindMyDoesNotAcceptAnUnconfirmedTrustedPrompt(t *testing.T) {
	for _, change := range []func(*icloud.NativeBridgeSessionState){
		func(s *icloud.NativeBridgeSessionState) { s.Active = false },
		func(s *icloud.NativeBridgeSessionState) { s.State.CodeRequested = false },
		func(s *icloud.NativeBridgeSessionState) { s.State.Auth.AccountID = "fixture-other-account" },
	} {
		fixture := applePromptFixture(t)
		apple, challenge := fixture.apple, fixture.challenge
		open := apple.openDevicePrompt
		apple.openDevicePrompt = func(ctx context.Context, req icloud.OpenNativeBridgeSessionRequest) (appleDevicePromptSession, error) {
			session, err := open(ctx, req)
			change(&session.(*appleDevicePromptFixture).state)
			return session, err
		}
		if err := apple.RequestTrustedDevicePrompt(t.Context(), t.Context(), challenge); err == nil || challenge.AwaitingCode() {
			t.Fatal("Apple prompt must be active on the exact account with delivery requested")
		}
		select {
		case <-fixture.sessions[0].closed:
		default:
			t.Fatal("an unconfirmed Apple prompt was left open")
		}
	}
}

func TestAppleFindMyTrustedPromptRejectsOutsideTrustBoundary(t *testing.T) {
	for _, address := range []string{"badapple.com:443", "example.com:443", "apple.com:8443", "apple.com"} {
		if conn, err := dialAppleDevicePrompt(t.Context(), "tcp", address); conn != nil || !errors.Is(err, ErrUnavailable) {
			t.Fatalf("outside Apple trust boundary was admitted: %s", address)
		}
	}
}
