package api

import (
	"context"
	"slices"
	"strings"

	"most/core/networks"
	"most/core/sources/gphotos"
	"most/core/store"
)

type androidConnectionStatus struct {
	State     string                   `json:"state"`
	Providers []androidConnectionGroup `json:"providers,omitempty"`
}

type androidConnectionGroup struct {
	Provider string         `json:"provider"`
	Counts   map[string]int `json:"counts"`
}

// androidConnectionSnapshot is the foreground service's local read model. Account identities,
// provider errors, and profile settings stay in Core.
func (c *Core) androidConnectionSnapshot(ctx context.Context) (androidConnectionStatus, error) {
	c.mu.Lock()
	private, ready := c.settings.Incognito || c.storyPrivacyUnknown, c.ready
	unavailable := make(map[string]bool, len(c.bridges))
	for id, bridge := range c.bridges {
		unavailable[id] = !bridge.running
	}
	c.mu.Unlock()
	if private {
		return androidConnectionStatus{State: "private"}, nil
	}
	if !ready {
		return androidConnectionStatus{State: "startup"}, nil
	}
	accounts, err := c.reads.ListAccounts(ctx)
	if err != nil {
		return androidConnectionStatus{}, err
	}
	// ListAccounts reads the ordinary account table. Imported and paired history are projected
	// separately by accounts.list and do not contribute to live connection totals.
	groups := make(map[string]map[string]int)
	now := c.now()
	for _, account := range accounts {
		if !androidConnectionAccount(account) {
			continue
		}
		input := attentionInput{Since: c.watch.since(account.ID, account.State, now), Now: now}
		if account.Network == gphotos.Network {
			input.GPhotosSignIn = c.gphotosNeedsSignIn(ctx, c.reads)
		}
		status := androidReportedConnection(account, accountAttention(account, input) != nil, unavailable)
		provider := androidConnectionProvider(account.Network)
		if groups[provider] == nil {
			groups[provider] = make(map[string]int)
		}
		groups[provider][status]++
	}
	c.mu.Lock()
	private = c.settings.Incognito || c.storyPrivacyUnknown
	c.mu.Unlock()
	if private {
		return androidConnectionStatus{State: "private"}, nil
	}
	out := androidConnectionStatus{State: "ready"}
	for provider, counts := range groups {
		out.Providers = append(out.Providers, androidConnectionGroup{Provider: provider, Counts: counts})
	}
	slices.SortFunc(out.Providers, func(a, b androidConnectionGroup) int {
		return strings.Compare(a.Provider, b.Provider)
	})
	return out, nil
}

func androidConnectionAccount(account *store.Account) bool {
	switch account.Network {
	case "", "muxai", "tracking", store.FacebookExportNetwork, store.InstagramExportNetwork, store.LinkedInExportNetwork, "emailsig":
		return false
	}
	return account.State != "UNCONFIGURED" && (account.BridgeID == "" || account.LoginID != "")
}

func androidReportedConnection(account *store.Account, attention bool, unavailable map[string]bool) string {
	if account.LoggedOutLocally() {
		return "offline"
	}
	if attention {
		return "attention"
	}
	switch account.State {
	case "BAD_CREDENTIALS", "LOGGED_OUT", "NEEDS_REAUTH", "ACCESS_OFF", "CONTACTS_OFF", "UNKNOWN_ERROR":
		return "attention"
	case "OFF", "OFFLINE", "PAUSED", "DISCONNECTED", "STOPPED", "SMS_STANDBY":
		return "offline"
	}
	if account.BridgeID != "" {
		if down, present := unavailable[account.BridgeID]; !present || down {
			return "offline"
		}
	}
	switch account.State {
	case "CONNECTED", "RUNNING", "BACKFILLING":
		if androidLocalConnection(account.Network) {
			return "available"
		}
		return "connected"
	case "CONNECTING", "STARTING", "TRANSIENT_DISCONNECT", "BRIDGE_UNREACHABLE":
		return "connecting"
	default:
		return "unknown"
	}
}

func androidLocalConnection(network string) bool {
	switch network {
	case "androidcontacts", "androidcalendar", "androidsms", store.PhoneHistoryNetwork, "quickshare", "qrcontacts",
		"gphotos", "muxchat", "bitchat", "localsend", "kdeconnect":
		return true
	default:
		return false
	}
}

func androidConnectionProvider(network string) string {
	if androidLocalConnection(network) {
		return network
	}
	switch network {
	case "gmail", "outlook", "imap", "pop3", "github", "steam", "gcal", store.CalendarFeedNetwork:
		return network
	}
	if _, err := networks.Get(network); err == nil {
		return network
	}
	return "other"
}
