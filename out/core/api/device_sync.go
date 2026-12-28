package api

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"slices"
	"strings"

	"most/core/devicesync"
	"most/core/followupsync"
	"most/core/localmx"
	"most/core/secrets"
	"most/core/store"

	"maunium.net/go/mautrix/id"
)

const deviceSyncIdentityKey = "devicesync/state"

type deviceSyncRuntime = devicesync.Node[store.DeviceSyncChange]

func (c *Core) loadDeviceSyncIdentity() ([]byte, error) {
	value, err := c.secrets.Get(deviceSyncIdentityKey)
	if errors.Is(err, secrets.ErrNotFound) {
		return nil, nil
	}
	return []byte(value), err
}

func (c *Core) seedOwnDeviceChats() {
	raw, err := c.loadDeviceSyncIdentity()
	if err != nil {
		return
	}
	peers, err := devicesync.VerifiedOwnDeviceChatPins(raw)
	if err != nil {
		return
	}
	c.people.SetOwnMuxDevicePeers(peers)
	c.peopleReads.SetOwnMuxDevicePeers(peers)
}

func (c *Core) startDeviceSync() {
	options := devicesync.Options[store.DeviceSyncChange]{
		Chat: &devicesync.ChatOptions{Next: c.nextMuxChat, Receive: c.receiveMuxChat, Acknowledge: c.acknowledgeMuxChat},
		OwnDeviceChats: func(peers []string) {
			c.peopleReads.SetOwnMuxDevicePeers(peers)
			if c.people.SetOwnMuxDevicePeers(peers) {
				c.markPeopleDirty()
			}
		},
		Contacts: &devicesync.ContactOptions{
			Enabled: c.Store.ContactSyncEnabled, Enable: c.Store.EnableContactSync, Remove: c.Store.RemoveContactSync,
			Export: c.people.ExportContactSync, ExportOrdered: c.people.ExportOrderedContactSync,
			Apply: c.Store.ApplyContactSync, Change: c.markPeopleDirty,
		},
		ChatPins: &devicesync.ChatPinOptions{
			Export: c.Store.ExportDeviceChatPins, Apply: c.Store.ApplyDeviceChatPins,
			Remove: c.Store.RemoveDeviceChatPins, Change: c.publishHubChanged,
		},
		Followups: &devicesync.FollowupOptions{
			Request: c.Store.FollowupSyncRequest, Set: c.Store.SetFollowupSync, Export: c.Store.FollowupSyncExport,
			Defaults: &devicesync.FollowupDefaultOptions{State: c.Store.FollowupSyncDefault,
				Enable: c.Store.EnableFollowupSyncDefault, NativeReady: func() bool { return false }},
			Apply: func(ctx context.Context, device, peer string, batch followupsync.Batch) error {
				changed, err := c.Store.FollowupSyncApply(ctx, device, peer, batch, c.now().UnixMilli())
				if err != nil {
					return err
				}
				for _, f := range changed {
					c.publishFollowupChanged(store.GlobalProfile, f.ID, f.Revision)
				}
				return nil
			},
		},
		AnalyzerOwnership: &devicesync.AnalyzerOwnershipOptions{Handle: c.serveAnalyzerOwner, Observe: c.resumeAnalyzerOwnerPeer},
		AccountHistory:    c.serveDeviceAccountHistory,
		Load:              c.loadDeviceSyncIdentity,
		Save: func(value []byte) error {
			return c.secrets.Put(deviceSyncIdentityKey, string(value))
		},
		Allow:         func() bool { return !c.receiptPolicy().Incognito },
		LANRendezvous: runtime.GOOS == "darwin" || runtime.GOOS == "android",
		Export: func(ctx context.Context, after int64, limit int) (devicesync.Batch[store.DeviceSyncChange], error) {
			batch, err := c.Store.DeviceSyncExport(ctx, after, limit)
			return devicesync.Batch[store.DeviceSyncChange](batch), err
		},
		Cursor: c.Store.DeviceSyncCursor,
		Apply: func(ctx context.Context, peerID string, batch devicesync.Batch[store.DeviceSyncChange]) error {
			return c.Store.DeviceSyncApply(ctx, peerID, store.DeviceSyncBatch(batch))
		},
		State:  c.Store.DeviceSyncSetPeerState,
		Change: func() { c.publish(map[string]any{"type": "devicesync.changed"}) },
		// A history delta invalidates the display without invoking the incoming-message,
		// provider receipt, notification, or automation paths.
		Batch: func(peerID string) {
			c.publish(map[string]any{"type": "hub.changed"})
			c.publish(map[string]any{"type": "devicesync.history.changed", "peer_id": peerID})
		},
	}
	if c.cfg.MacHost {
		options.LiveText = &devicesync.LiveTextOptions[store.DeviceSyncChange]{Receive: c.receiveDeviceSyncLiveText}
	} else {
		options.LiveText = &devicesync.LiveTextOptions[store.DeviceSyncChange]{Export: c.exportDeviceSyncLiveText}
	}
	node, err := devicesync.New(c.ctx, options)
	if err != nil {
		options.OwnDeviceChats(nil)
		c.log.Warn().Msg("Device Sync could not load its local identity")
		return
	}
	c.deviceSync = node
	c.Store.SetDeviceChatPinPolicy(&store.DeviceChatPinPolicy{ExactRoom: exactDeviceSyncPinRoom, Authorized: node.ChatPinsAuthorized})
	c.people.ContactSyncAuthorization(node.ContactSyncAuthorized)
	c.peopleReads.ContactSyncAuthorization(node.ContactSyncAuthorized)
	if peers, err := c.Store.ContactSyncPeers(c.ctx); err == nil && len(peers) != 0 {
		c.markPeopleDirty()
	}
}

func exactDeviceSyncPinRoom(conv *store.Conversation, account *store.Account) bool {
	room := id.RoomID(conv.NativeID)
	bridge, key, ok := localmx.ParseRoomID(room)
	return ok && bridge == conv.Network && bridge == account.BridgeID && key.ID != "" &&
		string(key.Receiver) == account.LoginID && localmx.RoomIDFor(bridge, key) == room
}

func (c *Core) handleDeviceSync(method string, raw json.RawMessage) (any, error) {
	if c.deviceSync == nil {
		if method == "devicesync.status" {
			return devicesync.Status{Peers: []devicesync.Peer{}}, nil
		}
		return nil, devicesync.ErrUnavailable
	}
	if strings.HasPrefix(method, "devicesync.analyzer_owner_") {
		return c.handleAnalyzerOwner(method, raw)
	}
	if method == "devicesync.reconcile_account" {
		return c.reconcileDeviceAccountHistory(raw)
	}
	var params struct {
		LocalCandidates []string `json:"local_candidates"`
		Invite          string   `json:"invite"`
		Name            string   `json:"name"`
		Address         string   `json:"address"`
		PeerID          string   `json:"peer_id"`
		Purpose         string   `json:"purpose"`
		FollowupEnabled *bool    `json:"followup_enabled"`
		CoordinateHere  *bool    `json:"coordinate_here"`
	}
	if len(raw) != 0 && json.Unmarshal(raw, &params) != nil {
		return nil, devicesync.ErrInvalidResponse
	}
	// A host-supplied name is optional. Never infer it from an account's private label.
	switch {
	case params.Name != "":
	case runtime.GOOS == "android":
		params.Name = "Android"
	case runtime.GOOS == "darwin":
		params.Name = "Mac"
	default:
		params.Name = "Mux"
	}
	n := c.deviceSync
	ok := map[string]bool{"ok": true}
	switch method {
	case "devicesync.status":
		return c.deviceSyncStatus(), nil
	case "devicesync.followup_sync":
		if params.FollowupEnabled == nil || *params.FollowupEnabled && params.CoordinateHere == nil {
			return nil, devicesync.ErrInvalidResponse
		}
		local := params.CoordinateHere != nil && *params.CoordinateHere
		if err := n.SetFollowupSync(params.PeerID, local, *params.FollowupEnabled); err != nil {
			return nil, err
		}
		return ok, nil
	case "devicesync.invite":
		if runtime.GOOS == "android" && params.Address == "" {
			params.Address = devicesync.SelectLocalCandidate(params.LocalCandidates)
		}
		return n.InviteFor(params.Name, params.Address, params.Purpose)
	case "devicesync.preview":
		return n.Preview(params.Invite)
	case "devicesync.cancel_invite":
		n.CancelInvite()
		return ok, nil
	case "devicesync.pair":
		preview, err := n.Preview(params.Invite)
		if err != nil || preview.Purpose != params.Purpose {
			return nil, devicesync.ErrInvalidInvite
		}
		peer, err := n.Pair(c.ctx, params.Name, params.Invite, params.Address)
		if err != nil {
			return nil, err
		}
		return struct {
			Peer devicesync.Peer `json:"peer"`
		}{peer}, nil
	case "devicesync.sync":
		if err := n.Sync(params.PeerID); err != nil {
			return nil, err
		}
		return ok, nil
	case "devicesync.unpair":
		if err := n.Unpair(params.PeerID); err != nil {
			return nil, err
		}
		return ok, nil
	default:
		return nil, devicesync.ErrUnavailable
	}
}

func (c *Core) deviceSyncStatus() devicesync.Status {
	status := c.deviceSync.Status()
	if len(status.Peers) == 0 {
		return status
	}
	var pending map[string]int
	if slices.ContainsFunc(status.Peers, devicesync.Peer.IsOwnDevice) {
		pending, _ = c.peopleReads.ContactSyncStatus(c.ctx)
	}
	for i := range status.Peers {
		peer := &status.Peers[i]
		peer.FollowupCoordinator = c.deviceSync.FollowupCoordinator(c.ctx, peer.ID)
		if _, ok := c.deviceSync.MessagingPeer(peer.ID); ok {
			peer.ChatPending, _ = c.reads.CountMuxChatPending(c.ctx, muxChatAccount(peer.ID), muxChatNative(peer.ID))
		}
		peer.ContactPending = pending[peer.ID]
		if peer.IsOwnDevice() {
			peer.BackgroundProcessing = c.deviceSyncBackgroundProcessing(*peer)
		}
	}
	return status
}

func deviceSyncErrorCode(err error) string {
	switch {
	case errors.Is(err, devicesync.ErrInvalidInvite):
		return "device_sync_invalid_invite"
	case errors.Is(err, devicesync.ErrInvalidAddress):
		return "device_sync_invalid_address"
	case errors.Is(err, devicesync.ErrInvalidName):
		return "device_sync_invalid_name"
	case errors.Is(err, devicesync.ErrPaused):
		return "device_sync_paused"
	case errors.Is(err, devicesync.ErrBusy):
		return "device_sync_busy"
	case errors.Is(err, devicesync.ErrPeerLimit):
		return "device_sync_peer_limit"
	case errors.Is(err, devicesync.ErrAccountHistoryUnsupported):
		return "device_sync_account_history_unsupported"
	case errors.Is(err, devicesync.ErrUntrusted), errors.Is(err, devicesync.ErrPeerNotFound):
		return "device_sync_peer_unavailable"
	default:
		return "device_sync_unavailable"
	}
}
