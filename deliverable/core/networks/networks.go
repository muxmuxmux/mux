// Package networks knows the bridgev2 connectors linked into the core and how to configure each.
package networks

import (
	"context"
	"fmt"
	"sort"

	"gopkg.in/yaml.v3"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/bridgeconfig"
)

// Settings holds the user-provided values some networks need.
type Settings struct {
	Telegram struct {
		APIID   int    `json:"api_id"`
		APIHash string `json:"api_hash,omitempty"`
	} `json:"telegram"`
	DeviceName string `json:"device_name,omitempty"`
	// Incognito withholds read receipts and typing from every network (chat-networks.md).
	Incognito bool `json:"incognito,omitempty"`
}

// Network is one linked chat network.
type Network struct {
	// ID is both the bridgev2 bridge ID and the most_account network name.
	ID          string
	DisplayName string
	// NeedsConfig explains what the user must provide before the network can start ("" = ready).
	NeedsConfig func(s *Settings) string
	// New builds a fresh, configured connector.
	New func(s *Settings) (bridgev2.NetworkConnector, error)
	// Wake checks one login's connection after the phone woke or changed network (apps.md), or is
	// nil when the network checks itself.
	Wake func(ctx context.Context, client bridgev2.NetworkAPI) WakeResult
}

var registry = map[string]*Network{}

func register(n *Network) {
	if _, ok := registry[n.ID]; ok {
		panic("network registered twice: " + n.ID)
	}
	if n.NeedsConfig == nil {
		n.NeedsConfig = func(*Settings) string { return "" }
	}
	registry[n.ID] = n
}

// Get returns a linked network by ID.
func Get(id string) (*Network, error) {
	n, ok := registry[id]
	if !ok {
		return nil, fmt.Errorf("network %q is not linked into this build (have %v)", id, IDs())
	}
	return n, nil
}

// IDs lists the linked networks in a stable order.
func IDs() []string {
	order := map[string]int{"whatsapp": 0, "telegram": 1, "messenger": 2, "gmessages": 3}
	ids := make([]string, 0, len(registry))
	for id := range registry {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		oi, iok := order[ids[i]]
		oj, jok := order[ids[j]]
		if iok && jok {
			return oi < oj
		} else if iok != jok {
			return iok
		}
		return ids[i] < ids[j]
	})
	return ids
}

// loadDefaults fills a connector's config struct from its built-in example config.
func loadDefaults[T any](connector bridgev2.NetworkConnector) (*T, error) {
	example, data, _ := connector.GetConfig()
	cfg, ok := data.(*T)
	if !ok {
		return nil, fmt.Errorf("unexpected config type %T", data)
	}
	if err := yaml.Unmarshal([]byte(example), cfg); err != nil {
		return nil, fmt.Errorf("failed to parse default config: %w", err)
	}
	return cfg, nil
}

// BridgeConfig is the bridgev2 configuration shared by every network.
func BridgeConfig(commandPrefix string) *bridgeconfig.BridgeConfig {
	return &bridgeconfig.BridgeConfig{
		CommandPrefix:             commandPrefix,
		PersonalFilteringSpaces:   false,
		PrivateChatPortalMeta:     true,
		SplitPortals:              true,
		NoBridgeInfoStateKey:      true,
		BridgeStatusNotices:       "none",
		BridgeMatrixLeave:         false,
		DeduplicateMatrixMessages: true,
		CrossRoomReplies:          true,
		KickMatrixUsers:           false,
		EnableSendStateRequests:   false,
		PhoneNumbersInProfile:     true,
		Permissions: bridgeconfig.PermissionConfig{
			"*": {SendEvents: true, Commands: false, Login: true, DoublePuppet: true, Admin: true},
		},
		// Human-like history: about what a phone app loads at first, no background paging.
		Backfill: bridgeconfig.BackfillConfig{
			Enabled:              true,
			MaxInitialMessages:   50,
			MaxCatchupMessages:   500,
			UnreadHoursThreshold: 720,
		},
	}
}
