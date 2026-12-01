package api

import (
	"context"
	"encoding/json"
	"errors"

	"most/core/people"
	"most/core/sources/kdeconnect"
	"most/core/sources/localsend"
	"most/core/store"
)

type nearbyContactProfile struct {
	IdentityID  int64  `json:"identity_id"`
	PersonID    int64  `json:"person_id"`
	Name        string `json:"name"`
	DeviceType  string `json:"device_type,omitempty"`
	Fingerprint string `json:"fingerprint"`
	MarkedSelf  bool   `json:"marked_self"`
	ref         people.Ref
}

func (c *Core) readNearbyContactProfile(ctx context.Context, conversationID int64, profileID string) (*nearbyContactProfile, error) {
	conv, err := c.reads.GetConversation(ctx, conversationID)
	if err != nil || conv == nil || conv.Kind != "dm" ||
		(conv.Network != kdeconnect.Network && conv.Network != localsend.Network) {
		return nil, err
	}
	if profileID != "" && profileID != store.EverythingProfile {
		membership, err := c.reads.LoadMembership(ctx)
		if err != nil || !membership.In(conv, profileID) {
			return nil, err
		}
	}
	ids, err := c.reads.ConversationIdentities(ctx, conv.ID)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		identity, err := c.reads.GetIdentity(ctx, id)
		if err != nil {
			return nil, err
		}
		if identity == nil || identity.Network != conv.Network {
			continue
		}
		ref := people.Ref{Network: identity.Network, NativeID: identity.NativeID}
		out := nearbyContactProfile{IdentityID: id, ref: ref}
		if conv.Network == kdeconnect.Network {
			device, err := c.kdeConnectContact(ctx, id, identity.NativeID, profileID)
			if err != nil {
				return nil, err
			}
			in := kdeconnect.Inbox{AccountID: conv.AccountID}
			if device == nil || in.ConversationID(device.ID) != conv.NativeID {
				continue
			}
			out.Name, out.DeviceType, out.Fingerprint = device.Name, device.Type, device.Fingerprint
		} else {
			in := localsend.Inbox{AccountID: conv.AccountID}
			if in.ConversationID(identity.NativeID) != conv.NativeID {
				continue
			}
			name, trusted, err := c.nearbyContactAlias(ctx, id, ref, profileID)
			if err != nil {
				return nil, err
			}
			if !trusted {
				continue
			}
			out.Name, out.Fingerprint = name, identity.NativeID
		}
		out.PersonID, _, _, err = c.reads.PersonOfIdentity(ctx, id)
		if err != nil {
			return nil, err
		}
		err = c.reads.DB.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM most_self_identity WHERE network = ? AND native_id = ? AND state = ?
		)`, identity.Network, identity.NativeID, people.SelfMine).Scan(&out.MarkedSelf)
		return &out, err
	}
	return nil, nil
}

func (c *Core) handleNearbyContactProfile(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	p, err := parse[struct {
		ConversationID int64  `json:"conversation_id"`
		ProfileID      string `json:"profile_id"`
		IdentityID     int64  `json:"identity_id"`
		Mine           *bool  `json:"mine"`
	}](raw)
	if err != nil {
		return nil, err
	}
	peer, err := c.readNearbyContactProfile(ctx, p.ConversationID, p.ProfileID)
	if err != nil || method == "nearby.contact_profile" {
		return peer, err
	}
	if peer == nil || peer.IdentityID != p.IdentityID || p.Mine == nil {
		return nil, errors.New("This device is no longer available in this profile")
	}
	if peer.MarkedSelf == *p.Mine {
		return peer, nil
	}
	state := ""
	if *p.Mine {
		state = people.SelfMine
	}
	change, err := c.people.MarkSelfRef(ctx, peer.ref, state)
	if err != nil {
		return nil, err
	}
	c.selfChanged(change)
	return c.readNearbyContactProfile(ctx, p.ConversationID, p.ProfileID)
}
