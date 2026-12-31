package api

import (
	"context"
	"slices"

	"most/core/devicesync"
	"most/core/store"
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
				ownMux:            peer.IsOwnDevice(),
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
				if err = c.ensureNearbyMuxChatPerson(ctx, current, conv); err != nil {
					return 0, err
				}
				return conv.ID, nil
			},
		})
	}
	return routes
}

// An own device can gain its exact chat on the first nearby tap. Use the normal grouping pass
// before returning its thread if the asynchronous pass has not placed it yet.
func (c *Core) ensureNearbyMuxChatPerson(ctx context.Context, peer devicesync.Peer, conv *store.Conversation) error {
	own, err := c.people.OwnMuxChat(ctx, peer.ID)
	if err != nil {
		return err
	}
	self, err := c.Store.SelfPersonIDs(ctx)
	if err != nil {
		return err
	}
	inMe := conv.ThreadKind == "person" && conv.ThreadPersonID != nil && slices.Contains(self, *conv.ThreadPersonID)
	if inMe == (peer.IsOwnDevice() && own) {
		return nil
	}
	change, err := c.people.Recompute(ctx)
	if err == nil {
		c.publishPeopleChange(change)
	}
	return err
}
