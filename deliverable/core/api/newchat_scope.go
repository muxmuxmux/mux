package api

import (
	"context"
	"errors"

	"most/core/people"
	"most/core/store"
)

type newChatScope struct {
	all           bool
	conversations map[int64]bool
	people        map[int64]bool
	accounts      map[string]bool
}

func (c *Core) newChatSelectionScope(profileID string) (newChatScope, error) {
	if profileID == "" || profileID == store.EverythingProfile {
		return newChatScope{all: true}, nil
	}
	conversations, people, err := c.Store.ProfileScope(c.ctx, profileID)
	if err != nil {
		return newChatScope{}, err
	}
	accounts, _, err := c.Store.ProfileAccounts(c.ctx, profileID)
	return newChatScope{conversations: conversations, people: people, accounts: accounts}, err
}

func (s newChatScope) person(id int64) bool       { return s.all || s.people[id] }
func (s newChatScope) conversation(id int64) bool { return s.all || s.conversations[id] }
func (s newChatScope) account(id string) bool     { return s.all || s.accounts[id] }

func canonicalNewChatProfile(profileID string) string {
	if profileID == "" {
		return store.EverythingProfile
	}
	return profileID
}

func (c *Core) addChatPhoneRecipient(profileID, raw string) (*people.PersonSummary, error) {
	phone := people.NormalizePhone(raw, "")
	if phone == "" {
		return nil, errors.New("enter a full phone number")
	}
	personID, err := c.Store.EnsureChatPhoneRecipient(c.ctx, canonicalNewChatProfile(profileID), phone)
	if err != nil {
		return nil, err
	}
	people, err := c.people.Summaries(c.ctx, []int64{personID})
	return people[personID], err
}

func (c *Core) pickerAddressRoutes(profileID string, personID int64) ([]DirectAddressRoute, error) {
	routes, err := c.directAddressRoutes(profileID, personID, "", "")
	if err != nil {
		return nil, err
	}
	phones, err := c.Store.ChatPhoneRecipients(c.ctx, canonicalNewChatProfile(profileID), personID)
	if err != nil {
		return nil, err
	}
	for _, phone := range phones {
		explicit, err := c.directAddressRoutes(profileID, 0, phone, "")
		if err != nil {
			return nil, err
		}
		routes = append(routes, explicit...)
	}
	return routes, nil
}

func (c *Core) pickerPersonVisible(ctx context.Context, profileID string, scope newChatScope, personID int64) (bool, error) {
	if scope.person(personID) {
		return true, nil
	}
	phones, err := c.Store.ChatPhoneRecipients(ctx, canonicalNewChatProfile(profileID), personID)
	if err != nil || len(phones) != 0 {
		return len(phones) != 0, err
	}
	routes, err := c.directAddressRoutes(profileID, personID, "", "")
	return len(routes) != 0, err
}
