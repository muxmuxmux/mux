package api

import (
	"context"

	"most/core/devicesync"
)

type nearbyMuxChatPeers interface {
	Status() devicesync.Status
	OnlineMessagingPeer(string) (devicesync.Peer, bool)
}

func (c *Core) nearbyMuxChatRoutes(peers nearbyMuxChatPeers, profileID string) []nearbyRoute {
	if c.receiptPolicy().Incognito {
		return nil
	}
	status := peers.Status()
	if !status.Enabled {
		return nil
	}
	var routes []nearbyRoute
	for _, paired := range status.Peers {
		peer, ok := peers.OnlineMessagingPeer(paired.ID)
		if !ok {
			continue
		}
		routes = append(routes, nearbyRoute{
			nearbyEndpoint: nearbyEndpoint{
				nearbyEndpointKey: nearbyEndpointKey{muxChatNetwork, muxChatAccount(peer.ID), peer.ID},
				Label:             peer.Name,
				Online:            true,
			},
			nativeID: muxChatNative(peer.ID),
			open: func(ctx context.Context) (int64, error) {
				current, online := peers.OnlineMessagingPeer(peer.ID)
				if !online || c.receiptPolicy().Incognito {
					return 0, errNearbyEndpointUnavailable
				}
				conv, err := c.openMuxChatInProfile(ctx, current, profileID)
				if err != nil {
					return 0, err
				}
				return conv.ID, nil
			},
		})
	}
	return routes
}
