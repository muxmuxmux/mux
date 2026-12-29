package api

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"most/core/graph"
	"most/core/people"
	"most/core/store"
)

type finderProvider struct{ name, url string }

var finderProviders = map[string]finderProvider{
	store.GoogleFindHubNetwork: {"Google Find Hub", "https://www.google.com/android/find"},
	store.AppleFindMyNetwork:   {"Apple Find My", "https://www.icloud.com/find/"},
}

func finderAccount(a *store.Account) bool {
	if a == nil || a.Kind != store.FinderAccountKind || a.BridgeID != "" {
		return false
	}
	_, ok := finderProviders[a.Network]
	return ok
}

type finderDeviceView struct {
	*store.FinderDevice
	ProviderURL  string        `json:"provider_url"`
	CanPlaySound bool          `json:"can_play_sound,omitempty"`
	MapContact   *graph.Person `json:"map_contact,omitempty"`
}

func viewFinderDevice(device *store.FinderDevice) *finderDeviceView {
	if device.Source == "" {
		device.Source = "manual"
	}
	return &finderDeviceView{FinderDevice: device, ProviderURL: finderProviders[device.Provider].url}
}

func filterSelfFinderIdentities(person *people.PersonDetail, allowedAccount func(string) bool) {
	person.Channels = slices.DeleteFunc(person.Channels, func(channel *people.Channel) bool {
		return channel.Network == store.AppleFindMyNetwork && !allowedAccount(channel.AccountID)
	})
	visible := map[string]bool{}
	for _, channel := range person.Channels {
		if channel.Network == store.AppleFindMyNetwork {
			visible[channel.NativeID] = true
		}
	}
	hidden := map[int64]bool{}
	person.Identities = slices.DeleteFunc(person.Identities, func(identity *people.IdentityInfo) bool {
		if identity.Source != store.AppleFinderSelfSource || visible[identity.NativeID] {
			return false
		}
		hidden[identity.ID] = true
		return true
	})
	if len(hidden) == 0 {
		return
	}
	if !slices.ContainsFunc(person.Channels, func(channel *people.Channel) bool { return channel.ID == person.ReplyConversationID }) {
		person.ReplyConversationID = 0
	}
	person.SelfMarked = slices.DeleteFunc(person.SelfMarked, func(id int64) bool { return hidden[id] })
	if !slices.ContainsFunc(person.Identities, func(identity *people.IdentityInfo) bool {
		return identity.Network == store.AppleFindMyNetwork
	}) {
		person.Networks = slices.DeleteFunc(person.Networks, func(network string) bool { return network == store.AppleFindMyNetwork })
	}
}

type finderScope struct {
	AccountID      string `json:"account_id"`
	ProfileID      string `json:"profile_id"`
	ConversationID int64  `json:"conversation_id"`
	PersonID       int64  `json:"person_id"`
	WithMapContact bool   `json:"with_map_contact"`
}

type finderSaveParams struct {
	finderScope
	DeviceID   string `json:"device_id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	LastSeenAt int64  `json:"last_seen_at"`
	Location   *struct {
		Lat *float64 `json:"lat"`
		Lng *float64 `json:"lng"`
	} `json:"location"`
}

func (c *Core) handleFinder(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	switch method {
	case "finder.accounts.create":
		return nil, errors.New("Sign in to a supported Find provider from Accounts.")
	case "finder.devices.save":
		p, err := parse[finderSaveParams](raw)
		if err != nil {
			return nil, err
		}
		return c.saveFinderDevice(ctx, p)
	case "finder.accounts.list", "finder.devices.list", "finder.devices.thread":
		p, err := parse[finderScope](raw)
		if err != nil {
			return nil, err
		}
		reader, release, err := c.reads.ReadSnapshot(ctx)
		if err != nil {
			return nil, err
		}
		defer release()
		if method == "finder.accounts.list" {
			return listFinderAccounts(ctx, reader, p.ProfileID)
		}
		if method == "finder.devices.thread" {
			device, err := finderDeviceThread(ctx, reader, p)
			if err != nil || device == nil {
				return device, err
			}
			if device.Source == "provider" {
				device.CanPlaySound = c.finderCanPlaySound(device.AccountID, device.DeviceID)
			}
			if p.WithMapContact {
				release()
				err = c.addFinderMapContacts(ctx, []*finderDeviceView{device})
			}
			return device, err
		}
		devices, err := listFinderDevices(ctx, reader, p)
		if err == nil && p.WithMapContact {
			release()
			err = c.addFinderMapContacts(ctx, devices)
		}
		return devices, err
	case "finder.routes.list", "finder.routes.set", "finder.routes.open", "finder.routes.ping":
		return c.handleFinderRoutes(ctx, method, raw)
	case "finder.accounts.refresh", "finder.accounts.refresh_status", "finder.devices.play_sound":
		return c.handleConnectedFinder(ctx, method, raw)
	default:
		return nil, errors.New("unknown Find devices operation")
	}
}

func (c *Core) addFinderMapContacts(ctx context.Context, devices []*finderDeviceView) error {
	var ids []int64
	seen := map[int64]bool{}
	for _, device := range devices {
		if device.Location != nil && !seen[device.PersonID] {
			ids = append(ids, device.PersonID)
			seen[device.PersonID] = true
		}
	}
	contacts, err := c.graph.MapObservationPeople(ctx, ids)
	if err != nil {
		return err
	}
	for _, device := range devices {
		if device.Location != nil {
			device.MapContact = contacts[device.PersonID]
		}
	}
	return nil
}

func finderName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || utf8.RuneCountInString(name) > 128 || strings.ContainsFunc(name, unicode.IsControl) {
		return "", errors.New("enter a name between 1 and 128 characters")
	}
	return name, nil
}

func listFinderAccounts(ctx context.Context, s *store.Store, profile string) ([]*store.Account, error) {
	allowed, all, err := s.ProfileAccounts(ctx, profile)
	if err != nil {
		return nil, err
	}
	accounts, err := s.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := []*store.Account{}
	for _, account := range accounts {
		if finderAccount(account) && (all || allowed[account.ID]) {
			out = append(out, account)
		}
	}
	return out, nil
}

func listFinderDevices(ctx context.Context, s *store.Store, q finderScope) ([]*finderDeviceView, error) {
	accounts, err := listFinderAccounts(ctx, s, q.ProfileID)
	if err != nil {
		return nil, err
	}
	var members *store.Membership
	if q.ProfileID != "" && q.ProfileID != store.EverythingProfile {
		members, err = s.LoadMembership(ctx)
		if err != nil {
			return nil, err
		}
	}
	out := []*finderDeviceView{}
	for _, account := range accounts {
		if q.AccountID != "" && account.ID != q.AccountID {
			continue
		}
		devices, err := s.FinderDevices(ctx, account.ID, 0, q.PersonID)
		if err != nil {
			return nil, err
		}
		for _, device := range devices {
			if members != nil {
				channel, err := s.GetConversation(ctx, device.ConversationID)
				if err != nil {
					return nil, err
				}
				if channel == nil || !members.In(channel, q.ProfileID) {
					continue
				}
			}
			out = append(out, viewFinderDevice(device))
		}
	}
	return out, nil
}

func finderDeviceThread(ctx context.Context, s *store.Store, q finderScope) (*finderDeviceView, error) {
	conversation, err := s.GetConversation(ctx, q.ConversationID)
	if err != nil || conversation == nil || conversation.ArchiveReadOnly {
		return nil, err
	}
	if q.AccountID != "" && q.AccountID != conversation.AccountID {
		return nil, nil
	}
	if _, ok := finderProviders[conversation.Network]; !ok {
		return nil, nil
	}
	accounts, all, err := s.ProfileAccounts(ctx, q.ProfileID)
	if err != nil || (!all && !accounts[conversation.AccountID]) {
		return nil, err
	}
	if !all {
		members, err := s.LoadMembership(ctx)
		if err != nil || !members.In(conversation, q.ProfileID) {
			return nil, err
		}
	}
	devices, err := s.FinderDevices(ctx, conversation.AccountID, conversation.ID, 0)
	if err != nil || len(devices) != 1 {
		return nil, err
	}
	return viewFinderDevice(devices[0]), nil
}

func (c *Core) saveFinderDevice(ctx context.Context, p finderSaveParams) (*finderDeviceView, error) {
	name, err := finderName(p.Name)
	if err != nil {
		return nil, err
	}
	if p.Status == "" {
		p.Status = "unknown"
	}
	if p.Status != "online" && p.Status != "offline" && p.Status != "unknown" {
		return nil, errors.New("choose online, offline or unknown")
	}
	now := c.now()
	if p.LastSeenAt < 0 || p.LastSeenAt > now.Add(5*time.Minute).UnixMilli() {
		return nil, errors.New("enter a valid last-seen time")
	}
	observation := store.FinderObservation{FinderStatus: store.FinderStatus{
		Status: p.Status, RecordedAt: now.UnixMilli(), LastSeenAt: p.LastSeenAt,
	}}
	if position := p.Location; position != nil {
		if position.Lat == nil || position.Lng == nil ||
			!(math.Abs(*position.Lat) <= 90 && math.Abs(*position.Lng) <= 180) {
			return nil, errors.New("enter a latitude from −90 to 90 and a longitude from −180 to 180")
		}
		observation.Location = &store.FinderPosition{Lat: *position.Lat, Lng: *position.Lng}
	}
	if p.DeviceID == "" {
		return nil, errors.New("New Find devices come from a signed-in provider.")
	}
	if id, err := uuid.Parse(p.DeviceID); err != nil || id.String() != p.DeviceID {
		return nil, store.ErrFinderDeviceMissing
	}
	account, err := c.Store.GetAccount(ctx, p.AccountID)
	if err != nil {
		return nil, err
	}
	if !finderAccount(account) || account.LoginID != "" {
		return nil, store.ErrFinderDeviceMissing
	}
	accounts, all, err := c.Store.ProfileAccounts(ctx, p.ProfileID)
	if err != nil {
		return nil, err
	}
	if !all && !accounts[account.ID] {
		return nil, store.ErrFinderDeviceMissing
	}
	device, err := c.Store.SaveFinderDevice(ctx, store.FinderDevice{AccountID: account.ID, Provider: account.Network,
		DeviceID: p.DeviceID, Name: name, FinderObservation: observation}, false)
	if err != nil {
		return nil, err
	}
	(*sink)(c).ConversationChanged(ctx, device.ConversationID)
	c.publish(map[string]any{"type": "finder.devices.changed", "account_id": account.ID})
	return viewFinderDevice(device), nil
}
