package api

import (
	"context"
	"errors"
	"slices"

	"most/core/people"
	"most/core/store"
)

// checkContactMergeScope reads Store directly because the engine holds its contact merge lock.
func (c *Core) checkContactMergeScope(ctx context.Context, profileID string, selected []*people.PersonSummary) error {
	if profileID == "" {
		return people.ErrSuggestionChanged
	}
	if profileID == store.EverythingProfile {
		if err := c.checkCompareProfile(ctx, profileID); !errors.Is(err, errCompareProfile) {
			return err
		}
		profiles, err := c.reads.ListProfiles(ctx)
		if err != nil {
			return err
		}
		// With no custom profiles the app presents Global with Everything's scope.
		if !slices.ContainsFunc(profiles, func(profile *store.Profile) bool { return !profile.Builtin() }) {
			if err := c.checkCompareProfile(ctx, store.GlobalProfile); !errors.Is(err, errCompareProfile) {
				return err
			}
		}
		return people.ErrSuggestionChanged
	}
	if err := c.checkCompareProfile(ctx, profileID); err != nil {
		if errors.Is(err, errCompareProfile) {
			return people.ErrSuggestionChanged
		}
		return err
	}
	scope, err := c.contactMergeVisibility(ctx, profileID)
	if err != nil {
		return err
	}
	for _, person := range selected {
		if !scope.includes(person) {
			return people.ErrContactMergeOutsideProfile
		}
	}
	return nil
}

type contactMergeVisibility struct {
	accounts map[string]bool
	outside  map[int64]bool
	all      bool
}

func (c *Core) contactMergeVisibility(ctx context.Context, profileID string) (contactMergeVisibility, error) {
	accounts, all, err := c.reads.ProfileAccounts(ctx, profileID)
	if err != nil {
		return contactMergeVisibility{}, err
	}
	outside, err := c.reads.PeopleWithConversationsOutsideProfile(ctx, profileID)
	return contactMergeVisibility{accounts: accounts, outside: outside, all: all}, err
}

func (s contactMergeVisibility) includes(person *people.PersonSummary) bool {
	return !s.outside[person.ID] && len(contactIdentitiesInAccounts(person.Identities, s.accounts, s.all)) == len(person.Identities)
}

func (c *Core) visibleContactSuggestions(ctx context.Context, profileID string, candidates map[int64]*people.PersonSummary) (map[int64]bool, error) {
	scope, err := c.contactMergeVisibility(ctx, profileID)
	if err != nil {
		return nil, err
	}
	visible := make(map[int64]bool, len(candidates))
	for id, person := range candidates {
		if scope.includes(person) {
			visible[id] = true
		}
	}
	return visible, nil
}
