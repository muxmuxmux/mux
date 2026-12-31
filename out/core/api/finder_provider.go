package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"

	"most/core/secrets"
	"most/core/sources/finder"
	"most/core/store"
)

const (
	finderRefreshInterval    = 15 * time.Minute
	finderRefreshMaxFailures = 3
	finderSoundInterval      = time.Minute
	finderSoundWindow        = time.Hour
	finderSoundLimit         = 6
)

type finderRuntime struct {
	mu          sync.Mutex
	ctx         context.Context
	cancel      context.CancelFunc
	wake        chan struct{}
	connections map[string]*finderConnection
	wg          sync.WaitGroup
}

type finderConnection struct {
	mu      sync.Mutex
	session finder.Session
	epoch   context.Context
	roster  atomic.Pointer[finderRoster]
}

type finderRoster struct {
	epoch   context.Context
	devices map[string]finder.Device
}

type finderRefreshState struct {
	Next              int64                    `json:"next_at"`
	WaitReason        string                   `json:"wait_reason,omitempty"`
	ProviderWaitUntil int64                    `json:"provider_wait_until,omitempty"`
	Failures          int                      `json:"failures,omitempty"`
	Refreshed         bool                     `json:"refreshed,omitempty"`
	LastFailure       *finderRefreshDiagnostic `json:"last_failure,omitempty"`
	LastSuccessAt     int64                    `json:"last_success_at,omitempty"`
}

// An older schedule omits the reason. Keep its deadline because it can include provider advice
// received during a canceled refresh or Play Sound, without a corresponding failure record.
func (s *finderRefreshState) deferCheck(at int64, reason string) bool {
	if at < s.Next || at == s.Next && (s.WaitReason == "retry_after" || s.WaitReason == reason) {
		return false
	}
	s.Next, s.WaitReason = at, reason
	return true
}

func (s *finderRefreshState) providerWait(retry *finder.RetryAfter) bool {
	reason := "retry_after"
	if retry.Fallback {
		reason = "rate_limit"
	}
	at := retry.At.UnixMilli()
	changed := at > s.ProviderWaitUntil
	s.ProviderWaitUntil = max(s.ProviderWaitUntil, at)
	return s.deferCheck(at, reason) || changed
}

func (s *finderRefreshState) backoff(now time.Time) {
	s.Failures = min(max(s.Failures, 0), finderRefreshMaxFailures-1) + 1
	s.deferCheck(now.Add(finderRefreshInterval<<(s.Failures-1)).UnixMilli(), "backoff")
}

type finderRefreshDiagnostic struct {
	Stage  string `json:"stage"`
	Kind   string `json:"kind"`
	Status int    `json:"status,omitempty"`
}

func finderRefreshFailure(stage string, err error) *finderRefreshDiagnostic {
	var apple *finder.AppleRefreshFailure
	var retry *finder.RetryAfter
	switch {
	case errors.As(err, &apple):
		return &finderRefreshDiagnostic{Stage: apple.Stage, Kind: apple.Kind, Status: apple.Status}
	case errors.Is(err, finder.ErrSignIn):
		return &finderRefreshDiagnostic{Stage: stage, Kind: "authentication-required"}
	case errors.As(err, &retry):
		return &finderRefreshDiagnostic{Stage: stage, Kind: "rate-limited"}
	default:
		return &finderRefreshDiagnostic{Stage: stage, Kind: "unavailable"}
	}
}

func finderSecretKey(id string) string { return "finder/session/" + id }

func connectedFinder(a *store.Account) bool {
	return finderAccount(a) && a.LoginID != "" && a.ID == a.LoginID && strings.HasPrefix(a.ID, a.Network+":provider:")
}

func (c *Core) finderConnector(network string) (finder.Connector, error) {
	switch network {
	case store.AppleFindMyNetwork:
		return finder.NewApple()
	default:
		return nil, finder.ErrUnavailable
	}
}

func (c *Core) finderConnection(id string) *finderConnection {
	r := &c.finder
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.connections == nil {
		r.connections = map[string]*finderConnection{}
	}
	connection := r.connections[id]
	if connection == nil {
		connection = &finderConnection{}
		r.connections[id] = connection
	}
	return connection
}

func (c *Core) finderForeground() context.Context {
	c.finder.mu.Lock()
	defer c.finder.mu.Unlock()
	return c.finder.ctx
}

func (c *Core) setFinderVisible(on bool) {
	r := &c.finder
	r.mu.Lock()
	defer r.mu.Unlock()
	if !on && r.cancel != nil {
		r.cancel()
		r.ctx, r.cancel, r.wake = nil, nil, nil
		return
	}
	if !on || r.ctx != nil || c.cfg.SecretsKey == "" || c.ctx.Err() != nil {
		return
	}
	r.ctx, r.cancel = context.WithCancel(c.ctx)
	r.wake = make(chan struct{}, 1)
	ctx, wake := r.ctx, r.wake
	r.wg.Go(func() { c.finderPoll(ctx, wake) })
}

func (c *Core) wakeFinderPoll() {
	c.finder.mu.Lock()
	defer c.finder.mu.Unlock()
	select {
	case c.finder.wake <- struct{}{}:
	default:
	}
}

func (c *Core) finderPoll(ctx context.Context, wake <-chan struct{}) {
	defer c.closeFinderEpoch(ctx)
	for ctx.Err() == nil {
		accounts, err := c.Store.ListAccounts(ctx)
		var next time.Time
		if err == nil {
			for _, account := range accounts {
				if ctx.Err() != nil {
					return
				}
				if !connectedFinder(account) || account.State == "BAD_CREDENTIALS" {
					continue
				}
				state, _ := c.refreshFinder(ctx, account.ID)
				due := time.UnixMilli(state.Next)
				if state.Next == 0 {
					due = c.now().Add(finderRefreshInterval)
				}
				if next.IsZero() || due.Before(next) {
					next = due
				}
			}
		} else {
			next = c.now().Add(finderRefreshInterval)
		}
		var timer *time.Timer
		var alarm <-chan time.Time
		if !next.IsZero() {
			timer = time.NewTimer(max(next.Sub(c.now()), time.Second))
			alarm = timer.C
		}
		select {
		case <-ctx.Done():
		case <-wake:
		case <-alarm:
		}
		if timer != nil {
			timer.Stop()
		}
	}
}

func (c *Core) closeFinderEpoch(ctx context.Context) {
	c.finder.mu.Lock()
	connections := make([]*finderConnection, 0, len(c.finder.connections))
	for _, connection := range c.finder.connections {
		connections = append(connections, connection)
	}
	c.finder.mu.Unlock()
	for _, connection := range connections {
		connection.mu.Lock()
		if connection.epoch == ctx {
			if connection.session != nil {
				_ = connection.session.Close()
			}
			connection.session, connection.epoch = nil, nil
			connection.roster.Store(nil)
		}
		connection.mu.Unlock()
	}
}

func (c *Core) refreshFinder(ctx context.Context, id string) (finderRefreshState, error) {
	var state finderRefreshState
	if ctx.Err() != nil || !c.appVisible() {
		return state, errors.New("Open Mux to refresh Find devices.")
	}
	account, err := c.Store.GetAccount(ctx, id)
	if err != nil || !connectedFinder(account) {
		return state, store.ErrFinderDeviceMissing
	}
	connection := c.finderConnection(id)
	connection.mu.Lock()
	defer connection.mu.Unlock()
	if ctx.Err() != nil || !c.appVisible() {
		return state, errors.New("Open Mux to refresh Find devices.")
	}
	account, err = c.Store.GetAccount(ctx, id)
	if err != nil || !connectedFinder(account) {
		return state, store.ErrFinderDeviceMissing
	}
	if account.State == "BAD_CREDENTIALS" {
		return state, finder.ErrSignIn
	}
	now := c.now()
	if _, err = c.Store.SourceStateJSON(ctx, id, "provider.refresh", &state); err != nil {
		return state, finder.ErrUnavailable
	}
	if state.Next > now.UnixMilli() {
		return state, nil
	}
	reserved, reservationFailed := false, false
	reserve := func(request context.Context) error {
		if err := request.Err(); err != nil {
			return err
		}
		if reserved {
			return nil
		}
		if reservationFailed {
			return finder.ErrUnavailable
		}
		next := state
		next.Next, next.WaitReason = c.now().Add(finderRefreshInterval).UnixMilli(), "interval"
		if err := c.Store.SetSourceStateJSON(request, id, "provider.refresh", next); err != nil {
			reservationFailed = true
			return finder.ErrUnavailable
		}
		state, reserved = next, true
		return nil
	}
	stage, err := c.readFinderDevices(ctx, connection, account, reserve)
	if ctx.Err() != nil {
		var retry *finder.RetryAfter
		if reserved && errors.As(err, &retry) && state.providerWait(retry) {
			if saveErr := c.Store.SetSourceStateJSON(c.ctx, id, "provider.refresh", state); saveErr != nil {
				return state, finder.ErrUnavailable
			}
		}
		return state, ctx.Err()
	}
	if err == nil {
		state.Failures, state.LastFailure = 0, nil
		state.LastSuccessAt = c.now().UnixMilli()
	} else {
		if reservationFailed {
			stage, err = "saved_refresh_schedule", finder.ErrUnavailable
		}
		state.LastFailure = finderRefreshFailure(stage, err)
		issue := zerolog.Ctx(ctx).Warn().Str("stage", state.LastFailure.Stage).Str("kind", state.LastFailure.Kind)
		if state.LastFailure.Status != 0 {
			issue.Int("status", state.LastFailure.Status)
		}
		issue.Msg("Find device refresh failed")
		connection.roster.Store(nil)
		if connection.session != nil {
			_ = connection.session.Close()
			connection.session = nil
		}
		state.backoff(c.now())
		var retry *finder.RetryAfter
		if errors.As(err, &retry) {
			state.providerWait(retry)
		}
	}
	if saveErr := c.Store.SetSourceStateJSON(ctx, id, "provider.refresh", state); saveErr != nil {
		return state, finder.ErrUnavailable
	}
	if errors.Is(err, finder.ErrSignIn) {
		_, _ = c.Store.SetAccountState(ctx, id, "BAD_CREDENTIALS", "", "Sign in again to refresh these devices.", "")
		c.publishAccount(id)
	}
	c.publish(map[string]any{"type": "finder.devices.changed", "account_id": id})
	state.Refreshed = err == nil
	return state, err
}

func (c *Core) readFinderDevices(ctx context.Context, connection *finderConnection, account *store.Account,
	reserve func(context.Context) error) (string, error) {
	if connection.epoch != ctx && connection.session != nil {
		_ = connection.session.Close()
		connection.session = nil
	}
	key := finderSecretKey(account.ID)
	save := func(credential []byte) error { return c.secrets.Put(key, string(credential)) }
	request := finder.WithRefreshReservation(ctx, reserve)
	readSnapshot := true
	var devices []finder.Device
	var err error
	if connection.session == nil {
		secret, err := c.secrets.Get(key)
		if errors.Is(err, secrets.ErrNotFound) {
			return "saved_session_missing", finder.ErrSignIn
		}
		if err != nil {
			return "saved_session_read", finder.ErrUnavailable
		}
		connector, err := c.finderConnector(account.Network)
		if err != nil {
			return "open", err
		}
		connection.session, err = connector.Open(request, account.ID, []byte(secret), save)
		if err != nil {
			return "open", err
		}
		connection.epoch = ctx
	} else {
		readSnapshot = false
		devices, err = connection.session.Refresh(request)
		if errors.Is(err, finder.ErrSignIn) {
			if resumer, ok := connection.session.(interface {
				Resume(context.Context, finder.SaveRenewedSession) (finder.Session, error)
			}); ok {
				replacement, resumeErr := resumer.Resume(request, save)
				if resumeErr != nil {
					return "renew", resumeErr
				}
				_ = connection.session.Close()
				connection.session = replacement
				readSnapshot, err = true, nil
			}
		}
		if err != nil {
			return "refresh", err
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	saveSession := func() bool {
		credential, err := connection.session.Credentials()
		return err == nil && save(credential) == nil
	}
	if !saveSession() {
		return "saved_session_write", finder.ErrUnavailable
	}
	if readSnapshot {
		if locator, ok := connection.session.(interface {
			LocationsAfterOpen(context.Context) ([]finder.Device, error)
		}); ok {
			devices, err = locator.LocationsAfterOpen(request)
			if err == nil && !saveSession() {
				return "saved_session_write", finder.ErrUnavailable
			}
		} else {
			devices, err = connection.session.Devices()
		}
		if err != nil {
			return "snapshot", err
		}
	}
	roster, err := c.projectFinderDevices(ctx, account, devices)
	if err != nil {
		return "save_observations", err
	}
	connection.roster.Store(&finderRoster{epoch: ctx, devices: roster})
	return "", nil
}

func (c *Core) projectFinderDevices(ctx context.Context, account *store.Account, devices []finder.Device) (map[string]finder.Device, error) {
	roster := make(map[string]finder.Device, len(devices))
	order := make([]string, 0, len(devices))
	ownedIDs := make(map[string]bool)
	for _, source := range devices {
		if source.ID == "" || len(source.ID) > 1024 {
			continue
		}
		id := finder.DeviceID(source.ID)
		if previous, repeated := roster[id]; repeated {
			delete(ownedIDs, id)
			previous.Duplicate = true
			if previous.AccountOwned != source.AccountOwned || previous.FamilyShared != source.FamilyShared {
				previous.AccountOwned = false
				previous.FamilyShared = false
			}
			previous.CanPlaySound = false
			roster[id] = previous
			continue
		}
		if source.FamilyShared || source.Duplicate {
			source.CanPlaySound = false
		}
		order = append(order, id)
		roster[id] = source
		if source.AccountOwned && !source.FamilyShared && !source.Duplicate {
			ownedIDs[id] = true
		}
	}
	// Resolve the whole roster before persisting anything that might be read as ownership evidence.
	for _, id := range order {
		source := roster[id]
		name, err := finderName(source.Name)
		if err != nil {
			name = "Find device"
		}
		now := c.now()
		seen := int64(0)
		if source.LastSeen.UnixMilli() > 0 && !source.LastSeen.After(now.Add(5*time.Minute)) {
			seen = source.LastSeen.UnixMilli()
		}
		model, _ := finderName(source.ModelName)
		deviceType, _ := finderName(source.DeviceType)
		observation := store.FinderObservation{
			FinderStatus: store.FinderStatus{Status: source.Status, RecordedAt: now.UnixMilli(), LastSeenAt: seen},
			ModelName:    model, DeviceType: deviceType, LocationDisabled: source.LocationDisabled,
		}
		switch {
		case source.FamilyShared:
			observation.Relationship = "family_shared"
		case source.AccountOwned:
			observation.Relationship = "owned"
		}
		if p := source.Position; !source.LocationDisabled && p != nil && math.Abs(p.Lat) <= 90 && math.Abs(p.Lng) <= 180 {
			observation.Location = &store.FinderPosition{
				Lat: p.Lat, Lng: p.Lng, Current: p.Current && seen > 0, ObservedAt: seen, ReceivedAt: now.UnixMilli(),
			}
		}
		device, err := c.Store.ObserveFinderDevice(ctx, store.FinderDevice{
			AccountID: account.ID, Provider: account.Network, DeviceID: id, Name: name, FinderObservation: observation,
		})
		if err != nil {
			return nil, err
		}
		(*sink)(c).ConversationChanged(ctx, device.ConversationID)
	}
	if account.Network == store.AppleFindMyNetwork {
		owned := slices.Sorted(maps.Keys(ownedIDs))
		if err := c.Store.SetSourceStateJSON(ctx, account.ID, store.AppleFinderOwnedDevicesState, owned); err != nil {
			return nil, err
		}
		c.markPeopleDirty()
	}
	return roster, nil
}

func (c *Core) finderCanPlaySound(accountID, deviceID string) bool {
	roster := c.finderConnection(accountID).roster.Load()
	return roster != nil && roster.epoch.Err() == nil && roster.devices[deviceID].CanPlaySound && c.appVisible()
}

func (c *Core) handleConnectedFinder(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	p, err := parse[finderScope](raw)
	if err != nil {
		return nil, err
	}
	if method == "finder.accounts.refresh" || method == "finder.accounts.refresh_status" {
		accounts, all, err := c.reads.ProfileAccounts(ctx, p.ProfileID)
		if err != nil || !all && !accounts[p.AccountID] {
			return nil, store.ErrFinderDeviceMissing
		}
		if method == "finder.accounts.refresh_status" {
			account, err := c.Store.GetAccount(ctx, p.AccountID)
			if err != nil || !connectedFinder(account) {
				return nil, store.ErrFinderDeviceMissing
			}
			var state finderRefreshState
			if _, err = c.Store.SourceStateJSON(ctx, p.AccountID, "provider.refresh", &state); err != nil {
				return nil, finder.ErrUnavailable
			}
			now := c.now().UnixMilli()
			if state.Next <= now {
				state.WaitReason = ""
			}
			if state.ProviderWaitUntil <= now {
				state.ProviderWaitUntil = 0
			}
			return state, nil
		}
		foreground := c.finderForeground()
		if foreground == nil || foreground.Err() != nil {
			return nil, errors.New("Open Mux to use Find devices.")
		}
		return c.refreshFinder(foreground, p.AccountID)
	}
	foreground := c.finderForeground()
	if foreground == nil || foreground.Err() != nil || !c.appVisible() {
		return nil, errors.New("Open Mux to use Find devices.")
	}
	device, err := finderDeviceThread(ctx, c.reads, p)
	if err != nil || device == nil || device.Source != "provider" {
		return nil, finder.ErrSoundUnavailable
	}
	return c.playFinderSound(foreground, device)
}

type finderSoundAttempt struct {
	Device string `json:"device"`
	At     int64  `json:"at"`
}

type finderSoundState struct {
	Attempts []finderSoundAttempt `json:"attempts"`
	RetryAt  int64                `json:"retry_at,omitempty"`
}

func (s *finderSoundState) reserve(device string, now time.Time) error {
	ms := now.UnixMilli()
	if len(s.Attempts) > finderSoundLimit {
		return finder.ErrUnavailable
	}
	kept := s.Attempts[:0]
	wait := s.RetryAt
	for _, attempt := range s.Attempts {
		if attempt.At <= ms-finderSoundWindow.Milliseconds() {
			continue
		}
		kept = append(kept, attempt)
		if attempt.Device == device {
			wait = max(wait, attempt.At+finderSoundInterval.Milliseconds())
		}
	}
	if len(kept) >= finderSoundLimit {
		wait = max(wait, kept[0].At+finderSoundWindow.Milliseconds())
	}
	if wait > ms {
		return fmt.Errorf("Play Sound is available again at %s.", time.UnixMilli(wait).In(now.Location()).Format(time.Kitchen))
	}
	s.Attempts = append(kept, finderSoundAttempt{Device: device, At: ms})
	return nil
}

func (c *Core) playFinderSound(ctx context.Context, device *finderDeviceView) (any, error) {
	connection := c.finderConnection(device.AccountID)
	if !connection.mu.TryLock() {
		return nil, errors.New("Find My is checking this account. Try Play Sound again in a moment.")
	}
	defer connection.mu.Unlock()
	roster := connection.roster.Load()
	if ctx.Err() != nil || !c.appVisible() || roster == nil || roster.epoch != ctx || connection.session == nil {
		return nil, finder.ErrSoundUnavailable
	}
	target, ok := roster.devices[device.DeviceID]
	if !ok || !target.CanPlaySound {
		return nil, finder.ErrSoundUnavailable
	}
	var state finderSoundState
	if _, err := c.Store.SourceStateJSON(ctx, device.AccountID, "provider.sound", &state); err != nil {
		return nil, finder.ErrUnavailable
	}
	if err := state.reserve(device.DeviceID, c.now()); err != nil {
		return nil, err
	}
	if err := c.Store.SetSourceStateJSON(ctx, device.AccountID, "provider.sound", state); err != nil {
		return nil, finder.ErrUnavailable
	}
	if err := connection.session.PlaySound(ctx, target.ID); err != nil {
		var retry *finder.RetryAfter
		if errors.As(err, &retry) {
			// A reply can carry a provider deadline while the foreground context is closing.
			state.RetryAt = max(state.RetryAt, retry.At.UnixMilli())
			_ = c.Store.SetSourceStateJSON(c.ctx, device.AccountID, "provider.sound", state)
			var refresh finderRefreshState
			if _, readErr := c.Store.SourceStateJSON(c.ctx, device.AccountID, "provider.refresh", &refresh); readErr == nil && refresh.providerWait(retry) {
				if err := c.Store.SetSourceStateJSON(c.ctx, device.AccountID, "provider.refresh", refresh); err == nil {
					c.publish(map[string]any{"type": "finder.devices.changed", "account_id": device.AccountID})
				}
			}
			return nil, retry
		}
		if errors.Is(err, finder.ErrSignIn) {
			_ = connection.session.Close()
			connection.session = nil
			connection.roster.Store(nil)
			_, _ = c.Store.SetAccountState(ctx, device.AccountID, "BAD_CREDENTIALS", "", "Sign in again to use Play Sound.", "")
			c.publishAccount(device.AccountID)
			return nil, finder.ErrSignIn
		}
		return nil, errors.New("Could not confirm the Play Sound request. Check the device before trying again.")
	}
	return map[string]bool{"accepted": true}, nil
}
