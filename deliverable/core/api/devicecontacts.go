package api

import (
	"encoding/json"
	"fmt"

	"most/core/sources/devicecontacts"
)

// handleDeviceContacts answers contacts.device_sync (contacts.md "Phone contacts on Android"): the
// platform sends its whole address book, and the cards are made to match it.
func (c *Core) handleDeviceContacts(method string, params json.RawMessage) (result any, ok bool, err error) {
	if method == "contacts.device_state" {
		// The platform reports what the core can't see: access turned off, or a sync that failed.
		p, err := parse[struct {
			Network string `json:"network"`
			State   string `json:"state"` // "off" or "error"
			Message string `json:"message"`
		}](params)
		if err != nil {
			return nil, true, err
		}
		if p.Network == "" {
			p.Network = "androidcontacts"
		}
		state, msg := devicecontacts.StateError, p.Message
		if p.State == "off" {
			state, msg = devicecontacts.StateAccessOff, "Contacts access off"
		}
		if err = devicecontacts.SetState(c.ctx, c.Store, p.Network, state, msg); err != nil {
			return nil, true, err
		}
		c.publishAccount(devicecontacts.AccountID(p.Network))
		return nil, true, nil
	}
	if method != "contacts.device_sync" {
		return nil, false, nil
	}
	ok = true
	p, err := parse[struct {
		Network  string                   `json:"network"`
		Region   string                   `json:"region"`
		Contacts []devicecontacts.Contact `json:"contacts"`
	}](params)
	if err != nil {
		return nil, ok, err
	}
	if p.Network == "" {
		p.Network = "androidcontacts"
	}
	if p.Network != "androidcontacts" && p.Network != "maccontacts" {
		return nil, ok, fmt.Errorf("unknown device contacts network %q", p.Network)
	}
	res, err := devicecontacts.Sync(c.ctx, devicecontacts.Options{
		Network: p.Network, Store: c.Store, Blobs: c.blobs,
		AvatarURI: func(hash string) string { return string(c.blobs.URI(hash)) },
	}, p.Region, p.Contacts)
	if err != nil {
		return nil, ok, err
	}
	c.log.Info().Str("network", p.Network).Int("cards", res.Cards).Int("changed", res.Changed).Int("removed", res.Removed).
		Msg("Synced device contacts")
	c.publishAccount(devicecontacts.AccountID(p.Network))
	c.graphCards(p.Network, params)
	if res.Changed > 0 || res.Removed > 0 {
		c.markPeopleDirty()
	}
	return res, ok, nil
}
