package api

import "most/core/store"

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
