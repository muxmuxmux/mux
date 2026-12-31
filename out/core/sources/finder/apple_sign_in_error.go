package finder

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/portpowered/go-icloud/pkg/icloud"
)

var errAppleUntrustedOrigin = fmt.Errorf("Apple connection origin denied: %w", ErrUnavailable)

// AppleSignInFailure carries only a fixed operation, a recognized error class and an HTTP
// status. The original SDK error can contain session headers and Apple response data.
type AppleSignInFailure struct {
	Stage        string
	SDKOperation string
	Kind         string
	Status       int
	cause        error
}

func (failure *AppleSignInFailure) Error() string {
	switch failure.Kind {
	case "account-locked":
		return "Apple reported that this account is locked. Open Apple Find My to review your account."
	case "terms-required":
		return "Apple needs you to review its terms. Open Apple Find My to continue on Apple’s site."
	case "rate-limited":
		return "Apple asked Mux to wait before trying again."
	case "authentication-required", "unauthorized":
		if failure.Stage == "password" {
			return "Apple did not accept this sign-in. Check your account and password, or open Apple Find My to review any account prompts."
		}
		return "Apple did not authorize the verification step. Open Apple Find My to continue on Apple’s site."
	case "timeout", "transport":
		return "Mux couldn’t complete the connection to Apple. Check your connection, or open Apple Find My in your browser."
	case "canceled":
		return "Apple sign-in stopped. Keep Mux open while signing in."
	default:
		return "Mux couldn’t complete Apple sign-in. Open Apple Find My to review any account prompts and access your devices."
	}
}

func (failure *AppleSignInFailure) Unwrap() error { return failure.cause }

func appleSignInFailure(stage, operation string, err error) *AppleSignInFailure {
	failure := &AppleSignInFailure{Stage: stage, SDKOperation: operation, Kind: "unknown", cause: appleFailure(err)}
	var sdkError *icloud.ClientError
	if errors.As(err, &sdkError) {
		if kind := sdkError.Kind(); kind.Valid() {
			failure.Kind = string(kind)
		}
		if status := sdkError.StatusCode(); status >= 100 && status <= 599 {
			failure.Status = status
		}
	}
	var retry *RetryAfter
	switch {
	case errors.Is(err, context.Canceled):
		failure.Kind, failure.cause = "canceled", context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		failure.Kind = "timeout"
	case errors.Is(err, errAppleUntrustedOrigin):
		failure.Kind = "blocked-origin"
	case errors.As(failure.cause, &retry):
		failure.Kind = string(icloud.RateLimited)
	}
	return failure
}

// AppleRefreshFailure retains fixed diagnostics from Apple operations and unwraps
// to the same safe error as the refresh path.
type AppleRefreshFailure struct {
	*AppleSignInFailure
}

func (failure *AppleRefreshFailure) Error() string { return failure.cause.Error() }

func appleRefreshFailure(stage, operation string, err error) *AppleRefreshFailure {
	failure := appleSignInFailure(stage, operation, err)
	switch {
	case errors.Is(err, ErrSignIn):
		failure.Kind, failure.cause = "authentication-required", ErrSignIn
	case stage == "renew" && failure.Status == http.StatusMisdirectedRequest && failure.Kind != "rate-limited":
		// The saved-session request was refused. This status does not establish revoked credentials.
		failure.Kind = "renewal-refused"
	case failure.Kind == "unknown":
		failure.Kind = "unavailable"
	}
	return &AppleRefreshFailure{failure}
}
