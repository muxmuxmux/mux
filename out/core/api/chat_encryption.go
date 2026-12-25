package api

import (
	"context"

	"most/core/networks"
	"most/core/store"
)

func (c *Core) chatMessageEncryption(ctx context.Context, conv *store.Conversation) string {
	if conv.ArchiveReadOnly || conv.Request || (conv.Kind != "dm" && conv.Kind != "group") {
		return ""
	}
	network, err := networks.Get(conv.Network)
	if err != nil || network.MessageEncryption == nil {
		return ""
	}
	route, err := c.directBridgeRoute(conv)
	if err != nil || !network.MessageEncryption(ctx, route.login, route.portal) {
		return "unconfirmed"
	}
	return "end_to_end"
}
