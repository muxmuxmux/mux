package api

import (
	"context"
	"sync"

	"most/core/store"
)

func (c *Core) storiesChanged() {
	c.publish(map[string]any{"type": "graph.stories.changed"})
}

func supportsAccountStories(a *store.Account) bool {
	if a.Kind != "chat" {
		return false
	}
	switch a.Network {
	case "whatsapp", "messenger", "instagram", "telegram", "signal":
		return true
	default:
		return false
	}
}

func (c *Core) storyAccountEnabled(ctx context.Context, account string) bool {
	return account != "" && ctx.Err() == nil && c.accountPrefs(ctx, account).StoriesEnabled
}

// Some Graph views also show ordinary provider profile statuses. Keep those accounts in scope.
func (c *Core) storyProfileAccounts(ctx context.Context, profile string) (map[string]bool, error) {
	members, all, err := c.reads.ProfileAccounts(ctx, profile)
	if err != nil {
		return nil, err
	}
	accounts, err := c.reads.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool)
	for _, a := range accounts {
		if (all || members[a.ID]) && (!supportsAccountStories(a) || accountPrefsIn(ctx, c.reads, a.ID).StoriesEnabled) {
			out[a.ID] = true
		}
	}
	return out, nil
}

type accountStoryRequests struct {
	mu     sync.Mutex
	next   uint64
	active map[string]map[uint64]context.CancelFunc
}

func (r *accountStoryRequests) cancelLocked(account string) {
	for _, cancel := range r.active[account] {
		cancel()
	}
	delete(r.active, account)
}

// Enablement and admission share a lock. An active request stays canceled if the switch turns
// on again while it is finishing.
func (c *Core) storyAccountContext(ctx context.Context, account string) (context.Context, func(), bool) {
	r := &c.accountStories
	r.mu.Lock()
	defer r.mu.Unlock()
	if !c.storyAccountEnabled(ctx, account) {
		return nil, nil, false
	}
	a, err := c.Store.GetAccount(ctx, account)
	if err != nil || a == nil || !supportsAccountStories(a) || a.LoggedOutLocally() {
		return nil, nil, false
	}
	if r.active == nil {
		r.active = make(map[string]map[uint64]context.CancelFunc)
	}
	if r.active[account] == nil {
		r.active[account] = make(map[uint64]context.CancelFunc)
	}
	r.next++
	key := r.next
	run, cancel := context.WithCancel(ctx)
	r.active[account][key] = cancel
	return run, func() {
		cancel()
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.active[account], key)
		if len(r.active[account]) == 0 {
			delete(r.active, account)
		}
	}, true
}
