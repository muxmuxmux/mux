package api

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"most/core/sources"
	"most/core/sources/github"
	"most/core/store"
)

type profileOpenResult struct {
	PersonID         int64 `json:"person_id"`
	LinkedInResolved bool  `json:"linkedin_resolved"`
}

func (c *Core) handlePersonProfileOpen(ctx context.Context, raw json.RawMessage) (profileOpenResult, error) {
	p, err := parse[personHistoryRequest](raw)
	if err != nil {
		return profileOpenResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	active := func() bool { return c.personOnDemandAllowed(ctx, p) }
	if !active() {
		return profileOpenResult{}, nil
	}
	person, err := c.people.Person(ctx, p.PersonID)
	if err != nil || person == nil || person.IsSelf {
		return profileOpenResult{}, err
	}
	linked, done := context.WithTimeout(ctx, 12*time.Second)
	result := c.openLinkedInProfileWhile(linked, p.PersonID, p.ProfileID, active)
	done()
	if result.State == "available" && result.PersonID != p.PersonID {
		return profileOpenResult{PersonID: result.PersonID, LinkedInResolved: true}, nil
	}
	c.refreshPersonWhile(ctx, p.PersonID, p.ProfileID, "", 8*time.Second, active)
	c.refreshPersonGitHub(ctx, p)
	c.readPersonPublicHandles(ctx, person, p)
	return profileOpenResult{PersonID: result.PersonID, LinkedInResolved: result.State == "available"}, nil
}

func (c *Core) refreshPersonGitHub(ctx context.Context, p personHistoryRequest) {
	peers, err := c.reads.GitHubDiscussionParticipantsInProfile(ctx, p.ProfileID)
	if err != nil {
		return
	}
	targets := make(map[string]*github.Account)
	for _, account := range c.githubAccounts() {
		targets[account.ID()] = account
	}
	seen := map[[2]string]bool{}
	for _, peer := range peers {
		if !c.personOnDemandAllowed(ctx, p) {
			return
		}
		target := targets[peer.AccountID]
		key := [2]string{peer.AccountID, peer.Login}
		if peer.PersonID != p.PersonID || target == nil || seen[key] {
			continue
		}
		seen[key] = true
		step, cancel := context.WithTimeout(ctx, 8*time.Second)
		target.RefreshContactProfile(step, peer.Login, func() bool {
			if !c.personOnDemandAllowed(step, p) {
				return false
			}
			c.github.mu.Lock()
			current := c.github.accounts[peer.AccountID]
			c.github.mu.Unlock()
			if current == nil || current.acc != target {
				return false
			}
			account, err := c.reads.GetAccount(step, peer.AccountID)
			if err != nil || account == nil || account.State != sources.StateConnected {
				return false
			}
			currentPeers, err := c.reads.GitHubDiscussionParticipantsInProfile(step, p.ProfileID)
			return err == nil && slices.ContainsFunc(currentPeers, func(found store.GitHubDiscussionParticipant) bool {
				return found.PersonID == p.PersonID && found.AccountID == peer.AccountID && found.IdentityID == peer.IdentityID && found.Login == peer.Login
			})
		})
		cancel()
	}
}
