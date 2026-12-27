package api

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"most/core/store"
)

func (c *Core) followupTrackingCandidates(ctx context.Context, members *store.Membership, profile, query string, limit int) ([]inboxFollowupLinkView, error) {
	out := []inboxFollowupLinkView{}
	if c.receiptPolicy().Incognito {
		return out, nil
	}
	query = strings.ToLower(strings.TrimSpace(query))
	if utf8.RuneCountInString(query) > 128 {
		return out, nil
	}
	if limit <= 0 || limit > 25 {
		limit = 25
	}
	ids, err := c.reads.FollowupTrackingCandidates(ctx, query, limit*4)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		_, view, err := c.resolveFollowupLink(ctx, members, profile, store.InboxFollowupLink{Kind: "tracking", ID: id})
		if errors.Is(err, errInboxFollowupSource) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, view)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

func (c *Core) mutateFollowupTrackingLink(ctx context.Context, members *store.Membership, profile string, f *store.InboxFollowup, link store.InboxFollowupLink, remove bool) error {
	if c.receiptPolicy().Incognito {
		return errInboxFollowupSource
	}
	if remove {
		var attached store.InboxFollowupLink
		for _, old := range f.Links {
			if old.Kind == link.Kind && old.ID == link.ID {
				attached = old
				break
			}
		}
		if attached.ID == 0 {
			return nil
		}
		resolved, _, err := c.resolveFollowupLink(ctx, members, profile, attached)
		if err != nil && !errors.Is(err, errInboxFollowupSource) {
			return err
		}
		if err == nil && link.ConversationID != 0 && resolved.ConversationID != link.ConversationID {
			return errInboxFollowupSource
		}
		var aliases []int64
		if err == nil {
			for _, old := range f.Links {
				if old.Kind != link.Kind || old.ID == attached.ID {
					continue
				}
				current, _, err := c.resolveFollowupLink(ctx, members, profile, old)
				if err != nil && !errors.Is(err, errInboxFollowupSource) {
					return err
				}
				if err == nil && current.ConversationID == resolved.ConversationID {
					aliases = append(aliases, old.ID)
				}
			}
		}
		matches := func(old store.InboxFollowupLink) bool {
			return old.Kind == link.Kind && (old.ID == link.ID || slices.Contains(aliases, old.ID))
		}
		if f.Avatar != nil && f.Avatar.Link != nil && matches(*f.Avatar.Link) {
			f.Avatar = nil
		}
		f.Links = slices.DeleteFunc(f.Links, matches)
		return nil
	}
	resolved, _, err := c.resolveFollowupLink(ctx, members, profile, link)
	if err != nil {
		return err
	}
	for _, old := range f.Links {
		if old.Kind != link.Kind {
			continue
		}
		if old.ID == resolved.ID && old.Anchor != resolved.Anchor {
			return errInboxFollowupSource
		}
		current, _, err := c.resolveFollowupLink(ctx, members, profile, old)
		if err != nil && !errors.Is(err, errInboxFollowupSource) {
			return err
		}
		if err == nil && current.ConversationID == resolved.ConversationID {
			return nil
		}
	}
	if len(f.Links) >= 16 {
		return errors.New("a follow-up supports up to 16 links")
	}
	f.Links = append(f.Links, resolved)
	return nil
}
