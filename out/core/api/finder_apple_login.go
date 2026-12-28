package api

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"maunium.net/go/mautrix/bridgev2"

	"most/core/sources/finder"
	"most/core/store"
)

const appleFinderFlow = "apple_account"

var errAppleFinderAccountMismatch = errors.New("Use the Apple Account originally connected to these devices.")

type appleFinderLogin struct {
	core        *Core
	source      *finder.Apple
	challenge   *finder.AppleChallenge
	accountID   string
	profileID   string
	reconnectID string
}

func (c *Core) appleFinderNetwork() *NetworkInfo {
	info := &NetworkInfo{ID: store.AppleFindMyNetwork, DisplayName: "Apple Find My", Flows: []LoginFlow{}}
	if c.cfg.SecretsKey != "" {
		info.Running = true
		info.State = "RUNNING"
		info.Flows = []LoginFlow{{ID: appleFinderFlow, Name: "Sign in to Apple Account",
			Description: "Sign in with your Apple Account and an Apple verification code.",
			Recommended: true}}
	}
	return info
}

func (l *appleFinderLogin) Start(context.Context) (*bridgev2.LoginStep, error) {
	if l.core.finderForeground() == nil {
		return nil, errors.New("Open Mux to sign in to Apple Find My.")
	}
	return appleFinderStep(nil, ""), nil
}

func (l *appleFinderLogin) Cancel() {}

func (l *appleFinderLogin) FinderAccountID() string { return l.accountID }

func appleFinderStep(prompt *finder.AppleVerificationPrompt, problem string) *bridgev2.LoginStep {
	step := &bridgev2.LoginStep{
		Type: bridgev2.LoginStepTypeUserInput, StepID: "most.applefindmy.account",
		Instructions: "Sign in to Apple to connect the devices in Find My.",
		UserInputParams: &bridgev2.LoginUserInputParams{Fields: []bridgev2.LoginInputDataField{
			{ID: "email", Name: "Apple Account email", Type: bridgev2.LoginInputFieldTypeEmail},
			{ID: "password", Name: "Apple Account password", Type: bridgev2.LoginInputFieldTypePassword},
		}},
	}
	if prompt != nil && len(prompt.Options) > 0 {
		step.StepID = "most.applefindmy.method"
		if prompt.OptionRevision > 0 {
			step.StepID = fmt.Sprintf("most.applefindmy.method.%d", prompt.OptionRevision)
		}
		step.Instructions = "Choose a verification method. Continue to request delivery from Apple or to use a code you already have."
		step.UserInputParams.Fields = []bridgev2.LoginInputDataField{
			{ID: "method", Name: "Verification method", Type: bridgev2.LoginInputFieldTypeSelect, Options: prompt.Options},
		}
	} else if prompt != nil {
		step.StepID = "most.applefindmy.code"
		codeType := bridgev2.LoginInputFieldTypePassword
		step.Instructions = "If you have a six-digit code from a trusted Apple device, enter it here. Otherwise, open icloud.com/find in your browser to sign in."
		if prompt.TextCodeRequested {
			codeType = bridgev2.LoginInputFieldType2FACode
			step.Instructions = "Apple accepted the text request. Enter the six-digit code when it arrives."
		} else if prompt.TrustedDevicePromptRequested {
			step.Instructions = "Apple accepted the prompt request. Check your trusted Apple devices and enter the six-digit code when it appears."
		}
		step.UserInputParams.Fields = []bridgev2.LoginInputDataField{
			{ID: "code", Name: "Verification code", Type: codeType},
		}
	}
	if problem != "" {
		step.Instructions = problem + "\n\n" + step.Instructions
	}
	return step
}

func (l *appleFinderLogin) verificationStep(problem string) *bridgev2.LoginStep {
	prompt := l.challenge.Prompt()
	if prompt == nil {
		l.challenge = nil
	}
	return appleFinderStep(prompt, problem)
}

func (l *appleFinderLogin) SubmitUserInput(ctx context.Context, input map[string]string) (*bridgev2.LoginStep, error) {
	foreground := l.core.finderForeground()
	if foreground == nil || foreground.Err() != nil {
		return nil, errors.New("Return to Mux to finish signing in.")
	}
	request, cancel := context.WithTimeout(ctx, time.Minute)
	stop := context.AfterFunc(foreground, cancel)
	defer cancel()
	defer stop()
	var proof *finder.Verification
	var err error
	switch {
	case l.challenge == nil:
		proof, l.challenge, err = l.source.Authenticate(request, strings.TrimSpace(input["email"]), input["password"])
		if l.challenge != nil && err == nil {
			if !l.challenge.MatchesAccount(l.reconnectID) {
				l.challenge = nil
				return appleFinderStep(nil, errAppleFinderAccountMismatch.Error()), nil
			}
			return l.verificationStep(""), nil
		}
	case !l.challenge.AwaitingCode():
		if input["method"] == finder.AppleTrustedDevicePromptOption {
			err = l.source.RequestTrustedDevicePrompt(ctx, foreground, l.challenge)
		} else {
			err = l.source.SelectVerification(request, l.challenge, input["method"])
		}
		if err == nil {
			return l.verificationStep(""), nil
		}
	default:
		code := strings.ReplaceAll(strings.TrimSpace(input["code"]), " ", "")
		if len(code) != 6 || strings.ContainsFunc(code, func(ch rune) bool { return ch < '0' || ch > '9' }) {
			return l.verificationStep("Enter the six-digit Apple verification code."), nil
		}
		proof, err = l.source.Verify(request, l.challenge, code)
	}
	if err != nil {
		var failure *finder.AppleSignInFailure
		if errors.As(err, &failure) {
			event := zerolog.Ctx(ctx).Warn().Str("stage", failure.Stage).
				Str("sdk_operation", failure.SDKOperation).Str("kind", failure.Kind)
			if failure.Status != 0 {
				event.Int("status", failure.Status)
			}
			event.Msg("Apple Find My sign-in step failed")
		} else if errors.Is(err, finder.ErrSignIn) && l.challenge == nil {
			err = errors.New("Apple did not accept this sign-in. Check your account and password.")
		}
		return l.verificationStep(err.Error()), nil
	}
	if request.Err() != nil || !l.core.appVisible() || proof == nil {
		return nil, finder.ErrUnavailable
	}
	if err = l.core.saveFinderVerification(request, store.AppleFindMyNetwork, l.profileID, l.reconnectID, proof); err != nil {
		if errors.Is(err, errAppleFinderAccountMismatch) {
			l.challenge = nil
			return appleFinderStep(nil, err.Error()), nil
		}
		return nil, err
	}
	l.challenge = nil
	l.accountID = proof.AccountID
	return &bridgev2.LoginStep{
		Type: bridgev2.LoginStepTypeComplete, StepID: "most.applefindmy.complete",
		Instructions: "Apple Find My is connected. Your devices appear as they refresh.",
	}, nil
}

func (c *Core) validateAppleFinderReconnect(ctx context.Context, accountID, profileID string) error {
	account, err := c.Store.GetAccount(ctx, accountID)
	if err != nil || !connectedFinder(account) || account.Network != store.AppleFindMyNetwork {
		return store.ErrFinderDeviceMissing
	}
	accounts, all, err := c.reads.ProfileAccounts(ctx, profileID)
	if err != nil || !all && !accounts[accountID] {
		return store.ErrFinderDeviceMissing
	}
	return nil
}

func (c *Core) saveFinderVerification(ctx context.Context, network, profileID, reconnectID string, proof *finder.Verification) error {
	if c.cfg.SecretsKey == "" || !strings.HasPrefix(proof.AccountID, network+":provider:") || len(proof.Credentials) == 0 {
		return finder.ErrUnavailable
	}
	if reconnectID != "" && proof.AccountID != reconnectID {
		return errAppleFinderAccountMismatch
	}
	connection := c.finderConnection(proof.AccountID)
	connection.mu.Lock()
	defer connection.mu.Unlock()
	if reconnectID != "" {
		if err := c.validateAppleFinderReconnect(ctx, reconnectID, profileID); err != nil {
			return err
		}
	}
	existing, err := c.Store.GetAccount(ctx, proof.AccountID)
	if err != nil {
		return finder.ErrUnavailable
	}
	assign := existing == nil && profileID != "" && profileID != store.EverythingProfile && profileID != store.GlobalProfile
	if assign {
		profile, err := c.Store.GetProfile(ctx, profileID)
		if err != nil || profile == nil {
			return errors.New("The profile is unavailable. Reopen the profile to sign in.")
		}
	}
	key := finderSecretKey(proof.AccountID)
	previous, _ := c.secrets.Get(key)
	if err := c.secrets.Put(key, string(proof.Credentials)); err != nil {
		return finder.ErrUnavailable
	}
	if err := c.Store.UpsertAccount(ctx, &store.Account{
		ID: proof.AccountID, Kind: store.FinderAccountKind, Network: network, LoginID: proof.AccountID,
		RemoteName: proof.Label, State: "CONNECTED",
	}); err != nil {
		if previous != "" {
			_ = c.secrets.Put(key, previous)
		} else {
			_ = c.secrets.Delete(key)
		}
		return finder.ErrUnavailable
	}
	if assign {
		if err = c.Store.SetAccountMember(ctx, profileID, proof.AccountID, true); err != nil {
			_ = c.Store.DeleteAccountData(c.ctx, proof.AccountID)
			_ = c.secrets.Delete(key)
			return errors.New("Could not add the Find account to this profile.")
		}
	}
	_, _ = c.Store.SetAccountState(ctx, proof.AccountID, "CONNECTED", "", "", "")
	if connection.session != nil {
		_ = connection.session.Close()
		connection.session = nil
	}
	connection.roster.Store(nil)
	c.publishAccount(proof.AccountID)
	c.wakeFinderPoll()
	return nil
}
