package api

import (
	"context"
	"encoding/json"

	"most/core/people"
	"most/core/sources/kdeconnect"
	"most/core/store"
)

// The LocalSend connector supplies this read when durable reviewed fingerprints are available.
type localSendReviewedAliases interface {
	LocalSendReviewedAlias(context.Context, int64, string) (string, bool, error)
}

func (c *Core) nearbyContactAlias(ctx context.Context, identityID int64, ref people.Ref, profileID string) (string, bool, error) {
	switch ref.Network {
	case "localsend":
		if proofs, ok := any(c.reads).(localSendReviewedAliases); ok {
			if profileID == "" {
				profileID = store.EverythingProfile
			}
			return proofs.LocalSendReviewedAlias(ctx, identityID, profileID)
		}
	case kdeconnect.Network:
		return c.kdeConnectContactAlias(ctx, identityID, ref.NativeID, profileID)
	}
	return "", false, nil
}

func (c *Core) kdeConnectContactAlias(ctx context.Context, identityID int64, deviceID, profileID string) (string, bool, error) {
	raw, err := c.reads.Meta(ctx, kdeconnectConfigKey)
	if err != nil || raw == "" || !kdeconnect.ValidDeviceID(deviceID) {
		return "", false, err
	}
	var cfg kdeconnectConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return "", false, err
	}
	var name, fingerprint string
	for _, peer := range cfg.Trusted {
		if peer.ID == deviceID && len(peer.Cert) != 0 {
			name, fingerprint = peer.Name, kdeconnect.CertFingerprint(peer.Cert)
			break
		}
	}
	if fingerprint == "" {
		return "", false, nil
	}
	keys, err := c.reads.IdentityKeys(ctx, identityID)
	if err != nil {
		return "", false, err
	}
	matched := false
	for _, key := range keys {
		if key[0] == kdeconnect.Network {
			if key[1] != fingerprint {
				// Earlier conversations used device ID alone. Do not inherit a different pin's
				// identity or manual links if a different certificate now uses that device ID.
				return "", false, nil
			}
			matched = true
		}
	}
	if !matched {
		return "", false, nil
	}
	k := &c.kdeconnect
	k.mu.Lock()
	localID, err := c.kdeconnectIdentityLocked(false)
	k.mu.Unlock()
	if err != nil || localID == nil {
		return "", false, nil
	}
	accountID := kdeconnect.AccountID(localID.DeviceID)
	in := kdeconnect.Inbox{AccountID: accountID}
	id, _, err := c.reads.ConversationIDByNativeID(ctx, in.ConversationID(deviceID))
	if id == 0 || err != nil {
		return "", false, err
	}
	conversation, err := c.reads.GetConversation(ctx, id)
	if err != nil || conversation == nil || conversation.AccountID != accountID ||
		conversation.Network != kdeconnect.Network || conversation.Kind != "dm" {
		return "", false, err
	}
	if profileID != "" && profileID != store.EverythingProfile {
		membership, err := c.reads.LoadMembership(ctx)
		if err != nil || !membership.In(conversation, profileID) {
			return "", false, err
		}
	}
	var attached bool
	err = c.reads.DB.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM most_conversation_identity WHERE conversation_id = ? AND identity_id = ?
	)`, id, identityID).Scan(&attached)
	return name, attached, err
}

func nearbyProfile(ctx context.Context, profileID string) context.Context {
	if profileID == "" {
		profileID = store.EverythingProfile
	}
	return people.WithNearbyProfile(ctx, profileID)
}
