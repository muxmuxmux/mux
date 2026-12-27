package api

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"most/core/sources/kdeconnect"
	"most/core/store"
)

type finderRoute struct {
	RouteID      string `json:"route_id"`
	Network      string `json:"network"`
	Name         string `json:"name"`
	Verification string `json:"verification,omitempty"`
	CanOpen      bool   `json:"can_open"`
	CanPing      bool   `json:"can_ping"`
	Reason       string `json:"reason,omitempty"`
}

// finderRouteChoice is live routing data. Only the reviewed route's view is stored in Finder.
type finderRouteChoice struct {
	finderRoute
	peerID      string
	fingerprint string
	channel     *store.Conversation
}

type finderRouteList struct {
	Linked  *finderRoute  `json:"linked,omitempty"`
	Choices []finderRoute `json:"choices"`
}

var errFinderRouteUnavailable = errors.New("the original paired device is unavailable")

func (c *Core) handleFinderRoutes(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	p, err := parse[struct {
		finderScope
		RouteID string `json:"route_id"`
	}](raw)
	if err != nil {
		return nil, err
	}
	device, err := finderDeviceThread(ctx, c.reads, p.finderScope)
	if err != nil {
		return nil, err
	}
	if device == nil {
		return nil, store.ErrFinderDeviceMissing
	}
	choices, err := c.finderRouteChoices(ctx, p.ProfileID)
	if err != nil {
		return nil, err
	}
	list := finderRouteList{Choices: make([]finderRoute, 0, len(choices))}
	for _, choice := range choices {
		list.Choices = append(list.Choices, choice.finderRoute)
	}
	index := slices.IndexFunc(choices, func(choice finderRouteChoice) bool { return choice.RouteID == p.RouteID })

	if method == "finder.routes.set" {
		var raw []byte
		if p.RouteID != "" {
			if index < 0 {
				return nil, errFinderRouteUnavailable
			}
			list.Linked = &choices[index].finderRoute
			raw, err = json.Marshal(list.Linked)
			if err != nil {
				return nil, err
			}
		}
		if err = c.Store.SetFinderDeviceRoute(ctx, device.AccountID, device.DeviceID, string(raw)); err != nil {
			return nil, err
		}
		c.publish(map[string]any{"type": "finder.devices.changed", "account_id": device.AccountID})
		return list, nil
	}

	saved, err := c.reads.FinderDeviceRoute(ctx, device.AccountID, device.DeviceID)
	if err != nil {
		return nil, err
	}
	if saved != "" {
		var link finderRoute
		if err = json.Unmarshal([]byte(saved), &link); err != nil {
			return nil, err
		}
		link.CanOpen = false
		link.CanPing = false
		link.Reason = "The original pairing is unavailable"
		list.Linked = &link
		for _, choice := range choices {
			if choice.RouteID == link.RouteID {
				list.Linked = &choice.finderRoute
				break
			}
		}
	}
	if method == "finder.routes.list" {
		return list, nil
	}
	if index < 0 || list.Linked == nil || list.Linked.RouteID != p.RouteID || !c.appVisible() {
		return nil, errFinderRouteUnavailable
	}
	target := choices[index]
	if method == "finder.routes.open" && target.CanOpen {
		peer, ok := c.deviceSync.MessagingPeer(target.peerID)
		if !ok {
			return nil, errFinderRouteUnavailable
		}
		channel, err := c.openMuxChatInProfile(ctx, peer, p.ProfileID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"conversation_id": channel.ID, "title": channel.Title}, nil
	}
	if method == "finder.routes.ping" && target.CanPing {
		channel := target.channel
		if err = c.chatSendAccess(channel, chatSendProfile(p.ProfileID)); err != nil {
			return nil, err
		}
		if _, _, err = c.kdeChatSendTarget(channel, target.fingerprint); err != nil {
			return nil, err
		}
		inbox := &kdeconnect.Inbox{AccountID: channel.AccountID, Store: c.Store, Sink: (*sink)(c)}
		content := kdeconnect.NoticeContent(kdeconnect.PingText(""))
		content.Ping = true
		return c.sendKDEShareContext(ctx, channel, p.ProfileID, content, "", inbox, target.fingerprint)
	}
	return nil, errFinderRouteUnavailable
}

func (c *Core) finderRouteChoices(ctx context.Context, profile string) ([]finderRouteChoice, error) {
	allowed, all, err := c.reads.ProfileAccounts(ctx, profile)
	if err != nil {
		return nil, err
	}
	out := []finderRouteChoice{}
	if c.deviceSync != nil {
		for _, p := range c.deviceSync.Status().Peers {
			peer, ok := c.deviceSync.MessagingPeer(p.ID)
			if !ok {
				continue
			}
			accountID := muxChatAccount(peer.ID)
			// A Mux peer that has not opened its first chat is unassigned and belongs to Global.
			if !all && !allowed[accountID] {
				if profile != store.GlobalProfile {
					continue
				}
				account, err := c.reads.GetAccount(ctx, accountID)
				if err != nil {
					return nil, err
				}
				if account != nil {
					continue
				}
			}
			out = append(out, finderRouteChoice{peerID: peer.ID, finderRoute: finderRoute{
				RouteID: accountID, Network: muxChatNetwork, Name: peer.Name,
				Verification: shortFinderFingerprint(peer.ID), CanOpen: true,
			}})
		}
	}
	status := c.kdeconnectStatus()
	if status.AccountID != "" && (all || allowed[status.AccountID]) {
		inbox := &kdeconnect.Inbox{AccountID: status.AccountID}
		for _, device := range status.Devices {
			if !device.Paired || device.Fingerprint == "" {
				continue
			}
			id, _, err := c.reads.ConversationIDByNativeID(ctx, inbox.ConversationID(device.ID))
			if err != nil {
				return nil, err
			}
			channel, err := c.reads.GetConversation(ctx, id)
			if err != nil {
				return nil, err
			}
			if channel == nil || channel.AccountID != status.AccountID || !kdeconnectConversation(channel) ||
				channel.ArchiveReadOnly || channel.Kind != "dm" || channel.Request {
				continue
			}
			if err = c.chatSendAccess(channel, chatSendProfile(profile)); err != nil {
				continue
			}
			choice := finderRouteChoice{fingerprint: device.Fingerprint, channel: channel, finderRoute: finderRoute{
				RouteID: status.AccountID + "/" + device.ID + "/" + device.Fingerprint,
				Network: kdeconnect.Network, Name: device.Name, Verification: shortFinderFingerprint(device.Fingerprint),
				CanPing: device.Reachable && device.Takes(kdeconnect.TypePing),
			}}
			if !status.Running {
				choice.Reason = "Open KDE Connect in Accounts"
			} else if !device.Reachable {
				choice.Reason = "Device is offline"
			} else if !choice.CanPing {
				choice.Reason = "Device does not support Ping"
			}
			out = append(out, choice)
		}
	}
	slices.SortFunc(out, func(a, b finderRouteChoice) int {
		if byName := strings.Compare(a.Name, b.Name); byName != 0 {
			return byName
		}
		return strings.Compare(a.RouteID, b.RouteID)
	})
	return out, nil
}

func shortFinderFingerprint(fingerprint string) string {
	return fingerprint[max(len(fingerprint)-8, 0):]
}
