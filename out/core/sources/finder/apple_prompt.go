package finder

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"time"

	"github.com/portpowered/go-icloud/pkg/icloud"
)

const AppleTrustedDevicePromptOption = "Send a prompt to my trusted Apple devices"

const appleDevicePromptLifetime = 2 * time.Minute

type appleDevicePromptSession interface {
	State() (*icloud.NativeBridgeSessionState, error)
	VerifyCode(context.Context, icloud.VerifyNativeBridgeCodeRequest) (*icloud.NativeAuthResult, error)
	Close() error
}

type appleDevicePrompt struct {
	ctx     context.Context
	release func()
	session appleDevicePromptSession
}

func offersAppleDevicePrompt(challenge icloud.NativeAuthChallenge) bool {
	return challenge.HasTrustedDevices && len(challenge.BridgeBootstrap) > 0 &&
		challenge.SecurityKeyChallenge == nil && len(challenge.SecurityKeyNames) == 0
}

func (c *AppleChallenge) MatchesAccount(accountID string) bool {
	providerID := c.state.Auth.AccountID
	return accountID == "" || providerID == "" || accountID == AccountID(AppleNetwork, providerID)
}

func (a *Apple) RequestTrustedDevicePrompt(login, foreground context.Context, challenge *AppleChallenge) error {
	if challenge == nil || challenge.AwaitingCode() || !offersAppleDevicePrompt(challenge.state.Challenge) || a.openDevicePrompt == nil {
		return errors.New("Apple did not offer a new device prompt. Choose a verification method or open icloud.com/find.")
	}
	if login.Err() != nil || foreground.Err() != nil {
		return errors.New("Return to Mux to request an Apple device prompt.")
	}

	// SDK socket ownership follows this context. It outlives the form submission but not
	// the sign-in, the visible epoch, or the verification window.
	ctx, cancel := context.WithTimeout(login, appleDevicePromptLifetime)
	stop := context.AfterFunc(foreground, cancel)
	release := func() {
		stop()
		cancel()
	}
	var session appleDevicePromptSession
	handedOff := false
	defer func() {
		if !handedOff {
			release()
			if session != nil {
				_ = session.Close()
			}
		}
	}()
	state := challenge.state
	if challenge.promptAsked {
		if err := a.refreshAppleChoices(ctx, challenge, state); err != nil {
			return err
		}
		state = challenge.state
		if !offersAppleDevicePrompt(state.Challenge) {
			return errors.New("Apple did not offer another device prompt. Choose a different method or open icloud.com/find.")
		}
	}
	challenge.promptAsked = true
	var err error
	session, err = a.openDevicePrompt(ctx, icloud.OpenNativeBridgeSessionRequest{Auth: state.Auth, State: state})
	if err != nil {
		refreshState := state
		if session != nil {
			snapshot, stateErr := session.State()
			if ctx.Err() != nil || foreground.Err() != nil || stateErr != nil || snapshot == nil || !sameApplePromptAccount(state.Auth, snapshot.State.Auth) {
				challenge.options = nil
				return errors.New("Apple closed the device prompt. Sign in again or open icloud.com/find.")
			}
			refreshState = snapshot.State
			_ = session.Close()
		}
		if refreshErr := a.refreshAppleChoices(ctx, challenge, refreshState); refreshErr != nil {
			return refreshErr
		}
		return appleFailure(err)
	}
	if session == nil {
		return ErrUnavailable
	}
	snapshot, err := session.State()
	if err != nil || snapshot == nil || !sameApplePromptAccount(state.Auth, snapshot.State.Auth) || ctx.Err() != nil || foreground.Err() != nil {
		challenge.options = nil
		return errors.New("Apple did not confirm a prompt for this sign-in. Sign in again or open icloud.com/find.")
	}
	if !snapshot.Active || !snapshot.State.CodeRequested || snapshot.State.DeliveryMethod != icloud.TwoFactorDeliveryTrustedDevice {
		_ = session.Close()
		if err := a.refreshAppleChoices(ctx, challenge, snapshot.State); err != nil {
			return err
		}
		return errors.New("Mux couldn’t confirm an active Apple device prompt. Choose a verification method to continue.")
	}

	challenge.state = snapshot.State
	challenge.selected = &appleVerificationOption{label: AppleTrustedDevicePromptOption}
	challenge.devicePrompt = &appleDevicePrompt{ctx: ctx, release: release, session: session}
	handedOff = true
	return nil
}

func (a *Apple) verifyAppleDevicePrompt(ctx context.Context, challenge *AppleChallenge, code string) (*Verification, error) {
	prompt := challenge.devicePrompt
	// Apple closes this session even when it rejects the code. Returning to the picker allows
	// another deliberate choice without retrying a prompt in the background.
	challenge.devicePrompt, challenge.selected = nil, nil
	defer func() {
		prompt.release()
		_ = prompt.session.Close()
	}()
	if prompt.ctx.Err() != nil {
		challenge.options = nil
		return nil, errors.New("The Apple device prompt ended. Sign in again to request a new code.")
	}
	if err := ctx.Err(); err != nil {
		challenge.options = nil
		return nil, err
	}
	// The SDK can perform a trust request after verifying the socket proof. Its HTTP work
	// must also stop when the prompt owner ends, or when this code submission is cancelled.
	var verification context.Context
	var cancel context.CancelFunc
	if deadline, ok := ctx.Deadline(); ok {
		verification, cancel = context.WithDeadline(prompt.ctx, deadline)
	} else {
		verification, cancel = context.WithCancel(prompt.ctx)
	}
	stop := context.AfterFunc(ctx, cancel)
	defer func() {
		stop()
		cancel()
	}()
	result, err := prompt.session.VerifyCode(verification, icloud.VerifyNativeBridgeCodeRequest{Code: code})
	if prompt.ctx.Err() != nil {
		challenge.options = nil
		return nil, errors.New("The Apple device prompt ended during verification. Sign in again to request a new code.")
	}
	if err := ctx.Err(); err != nil {
		challenge.options = nil
		return nil, err
	}
	if err != nil {
		snapshot, stateErr := prompt.session.State()
		if stateErr != nil || snapshot == nil || !sameApplePromptAccount(challenge.state.Auth, snapshot.State.Auth) {
			challenge.options = nil
			return nil, errors.New("Apple closed this verification. Sign in again or open icloud.com/find.")
		}
		if refreshErr := a.refreshAppleChoices(verification, challenge, snapshot.State); refreshErr != nil {
			return nil, refreshErr
		}
		return nil, appleFailure(err)
	}
	if result == nil {
		challenge.options = nil
		return nil, errors.New("Apple didn’t return a verification result. Sign in again to request a new code.")
	}
	if !sameApplePromptAccount(challenge.state.Auth, result.State.Auth) {
		challenge.options = nil
		return nil, errors.New("Apple returned a different account. Restart sign-in with the Apple Account you want to connect.")
	}
	proof, err := appleVerificationProof(result)
	if err != nil {
		if refreshErr := a.refreshAppleChoices(verification, challenge, result.State); refreshErr != nil {
			return nil, refreshErr
		}
	}
	return proof, err
}

func (a *Apple) refreshAppleChoices(ctx context.Context, challenge *AppleChallenge, state icloud.NativeAuthState) error {
	challenge.options = nil
	fresh, err := a.sdk.GetAuthenticationChallenge(ctx, icloud.NativeAuthRequest{Auth: state.Auth, State: state})
	if err != nil || fresh == nil || ctx.Err() != nil || !sameApplePromptAccount(state.Auth, fresh.State.Auth) {
		return errors.New("Apple did not refresh the verification choices. Sign in again or open icloud.com/find.")
	}
	challenge.setChallengeState(fresh.State)
	challenge.promptAsked = false
	if len(challenge.options) == 0 {
		return errors.New("Apple did not offer a verification method Mux can use. Open icloud.com/find in your browser to sign in.")
	}
	return nil
}

func sameApplePromptAccount(before, after icloud.AuthContext) bool {
	return before.AccountID == "" || before.AccountID == after.AccountID
}

func dialAppleDevicePrompt(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || network != "tcp" || port != "443" || !appleServiceHost(host) {
		return nil, ErrUnavailable
	}
	return (&tls.Dialer{}).DialContext(ctx, network, address)
}
