// Package finder is the account-bound device discovery and sound contract used by Mux.
package finder

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"
)

var (
	ErrSignIn           = errors.New("Sign in again to reconnect this Find account.")
	ErrUnavailable      = errors.New("The Find service is unavailable. Try again later.")
	ErrSoundUnavailable = errors.New("This device is not available for Play Sound.")
)

type Device struct {
	ID, Name, Status string
	ModelName        string
	DeviceType       string
	LastSeen         time.Time
	Position         *Position
	LocationDisabled bool
	CanPlaySound     bool
	// Duplicate indicates that this exact device appeared twice in one provider roster.
	Duplicate bool
	// AccountOwned is positive provider evidence that the device is not family-shared.
	AccountOwned bool
	FamilyShared bool
}

type Position struct {
	Lat, Lng float64
	Current  bool
}

// Session is scoped to one verified provider account and one foreground context.
type Session interface {
	Devices() ([]Device, error)
	Refresh(context.Context) ([]Device, error)
	Credentials() ([]byte, error)
	PlaySound(context.Context, string) error
	Close() error
}

// SaveRenewedSession stores a verified renewal before opening the provider's device list.
type SaveRenewedSession func([]byte) error

type Connector interface {
	Open(context.Context, string, []byte, SaveRenewedSession) (Session, error)
}

type refreshReservationKey struct{}

// WithRefreshReservation lets a scheduled check reserve its durable slot before its first request.
func WithRefreshReservation(ctx context.Context, reserve func(context.Context) error) context.Context {
	return context.WithValue(ctx, refreshReservationKey{}, reserve)
}

// BeforeRefreshRequest checks cancellation and reserves the scheduled check at dispatch.
func BeforeRefreshRequest(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if reserve, ok := ctx.Value(refreshReservationKey{}).(func(context.Context) error); ok {
		return reserve(ctx)
	}
	return nil
}

type Verification struct {
	AccountID   string
	Label       string
	Credentials []byte
}

func AccountID(network, subject string) string {
	return fmt.Sprintf("%s:provider:%x", network, sha256.Sum256([]byte(subject)))
}

func DeviceID(nativeID string) string {
	return fmt.Sprintf("provider-%x", sha256.Sum256([]byte(nativeID)))
}

// RetryAfter is provider advice, separate from private response bodies and headers.
type RetryAfter struct {
	At time.Time
	// Fallback identifies a rate limit that came without an explicit retry time.
	Fallback bool
}

func (e *RetryAfter) Error() string { return "The Find service asked Mux to wait before trying again." }
