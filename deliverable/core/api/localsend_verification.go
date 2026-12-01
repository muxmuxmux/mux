package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"most/core/sources/localsend"
)

const (
	localsendVerificationMsgType = "io.mux.localsend.verification-request"
	localsendVerificationLabel   = "LocalSend verification request"
	localsendVerificationLimit   = 64
)

type localsendVerificationParams struct {
	ConversationID int64  `json:"conversation_id"`
	ProfileID      string `json:"profile_id"`
}

func (c *Core) localsendVerification(p localsendVerificationParams, send bool) (map[string]bool, error) {
	unavailable := map[string]bool{"supported": false}
	conv, err := c.Store.GetConversation(c.ctx, p.ConversationID)
	if err != nil {
		return nil, err
	}
	if !localsendConversation(conv) || conv.Kind != "dm" || p.ProfileID == "" {
		return nil, errors.New("LocalSend conversation unavailable")
	}
	membership, err := c.reads.LoadMembership(c.ctx)
	if err != nil {
		return nil, err
	}
	if !membership.In(conv, p.ProfileID) {
		return nil, errors.New("LocalSend conversation unavailable in this profile")
	}
	peer, inbox := c.localsendPeer()
	if peer == nil || inbox == nil || conv.AccountID != inbox.AccountID {
		if send {
			return nil, errors.New("LocalSend is off")
		}
		return unavailable, nil
	}
	fp, ok := inbox.DeviceOf(conv.NativeID)
	if !ok {
		return nil, errors.New("LocalSend conversation unavailable")
	}
	device, nearby := peer.Device(fp)
	if !nearby {
		if send {
			return nil, errors.New("This device is not nearby right now")
		}
		return unavailable, nil
	}
	if !send {
		supported, _ := peer.VerificationSupported(c.ctx, device)
		return map[string]bool{"supported": supported}, nil
	}
	request, err := peer.RequestVerification(c.ctx, device)
	if err != nil {
		if errors.Is(err, localsend.ErrVerificationUnsupported) ||
			errors.Is(err, localsend.ErrVerificationRateLimited) {
			return nil, err
		}
		if errors.Is(err, localsend.ErrFingerprint) {
			return nil, localsend.ErrFingerprint
		}
		return nil, errors.New("Could not confirm delivery of the LocalSend verification request")
	}
	native := inbox.ItemID("verification", localsendVerificationID(request))
	if _, err := inbox.Outgoing(c.ctx, conv.ID, native, localsendVerificationCard(request), time.Now(), "sent"); err != nil {
		return nil, errors.New("The verification request was delivered, but its chat card could not be saved")
	}
	return map[string]bool{"supported": true}, nil
}

type localsendVerificationReplay struct {
	Sender  string `json:"sender"`
	Expires int64  `json:"expires"`
}

func (c *Core) localsendReceiveVerification(ctx context.Context, inbox *localsend.Inbox, request localsend.VerificationRequest) error {
	c.localsend.verificationMu.Lock()
	defer c.localsend.verificationMu.Unlock()

	now := time.Now()
	if request.Expires <= now.Unix() {
		return errors.New("verification request expired")
	}
	key := "localsend.verification.replay." + request.Receiver
	raw, err := c.Store.Meta(ctx, key)
	if err != nil {
		return err
	}
	seen := make(map[string]localsendVerificationReplay)
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &seen); err != nil {
			return err
		}
	}
	id := localsendVerificationID(request)
	native := inbox.ItemID("verification", id)
	for k, entry := range seen {
		if entry.Expires <= now.Unix() {
			delete(seen, k)
			continue
		}
		if k == id {
			if prior, err := c.Store.ItemByNativeID(ctx, native); err != nil || prior != nil {
				return err
			}
			return localsend.ErrVerificationRateLimited
		}
		if entry.Sender == request.Sender {
			return localsend.ErrVerificationRateLimited
		}
	}
	if len(seen) >= localsendVerificationLimit {
		return localsend.ErrVerificationRateLimited
	}
	// Save admission before displaying the card so even an interrupted write or local
	// deletion cannot allow the same signed request to create another chat item.
	seen[id] = localsendVerificationReplay{Sender: request.Sender, Expires: request.Expires}
	updated, err := json.Marshal(seen)
	if err != nil {
		return err
	}
	if err = c.Store.SetMeta(ctx, key, string(updated)); err != nil {
		return err
	}
	device := localsend.Device{Fingerprint: request.Sender}
	conversationID, _, err := c.Store.ConversationIDByNativeID(ctx, inbox.ConversationID(request.Sender))
	if err != nil {
		return err
	}
	if conversationID == 0 {
		device.Alias = request.Alias
	}
	_, err = inbox.Incoming(ctx, device, native, localsendVerificationCard(request), now)
	return err
}

func localsendVerificationID(request localsend.VerificationRequest) string {
	sum := sha256.Sum256([]byte(request.Receiver + "/" + request.Sender + "/" + request.Nonce))
	return hex.EncodeToString(sum[:])
}

func localsendVerificationCard(request localsend.VerificationRequest) localsend.Content {
	payload, _ := json.Marshal(map[string]any{
		"msgtype": localsendVerificationMsgType, "body": localsendVerificationLabel,
		"sender_fingerprint": request.Sender, "receiver_fingerprint": request.Receiver,
		"expires": request.Expires,
	})
	return localsend.Content{Payload: payload, Summary: localsendVerificationLabel}
}
