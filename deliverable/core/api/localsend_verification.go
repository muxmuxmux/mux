package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"syscall"
	"time"

	"most/core/sources/localsend"
	"most/core/store"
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

func (c *Core) localsendVerificationConversation(p localsendVerificationParams) (*store.Conversation, error) {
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
	return conv, nil
}

func (c *Core) localsendVerification(p localsendVerificationParams, send bool) (map[string]bool, error) {
	unavailable := map[string]bool{"supported": false}
	conv, err := c.localsendVerificationConversation(p)
	if err != nil {
		return nil, err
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
			errors.Is(err, localsend.ErrVerificationRateLimited) ||
			errors.Is(err, localsend.ErrVerificationProbe) {
			return nil, err
		}
		if errors.Is(err, localsend.ErrFingerprint) {
			return nil, localsend.ErrFingerprint
		}
		return nil, errors.New("Could not confirm delivery of the LocalSend verification request")
	}
	if err := c.localsendSaveOutgoingProof(request); err != nil {
		return nil, errors.New("The verification request was delivered, but its proof could not be saved")
	}
	native := inbox.ItemID("verification", localsendVerificationID(request))
	if _, err := inbox.Outgoing(c.ctx, conv.ID, native, localsendVerificationCard(request), time.Now(), "sent"); err != nil {
		return nil, errors.New("The verification request was delivered, but its chat card could not be saved")
	}
	return map[string]bool{"supported": true}, nil
}

type localsendVerificationReplay struct {
	Sender   string `json:"sender"`
	Receiver string `json:"receiver,omitempty"`
	Expires  int64  `json:"expires"`
}

func (c *Core) localsendReceiveVerification(ctx context.Context, inbox *localsend.Inbox, request localsend.VerificationRequest) error {
	c.localsend.verificationMu.Lock()
	defer c.localsend.verificationMu.Unlock()

	now := time.Now()
	if request.Expires <= now.Unix() {
		return errors.New("verification request expired")
	}
	seen, err := c.localsendVerificationProofs(ctx, request.Receiver)
	if err != nil {
		return err
	}
	id := localsendVerificationID(request)
	native := inbox.ItemID("verification", id)
	incoming := 0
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
		if entry.Sender != request.Receiver {
			incoming++
		}
	}
	if incoming >= localsendVerificationLimit {
		return localsend.ErrVerificationRateLimited
	}
	// Save admission before displaying the card so even an interrupted write or local
	// deletion cannot allow the same signed request to create another chat item.
	seen[id] = verificationReplay(request)
	if err = c.saveLocalSendVerificationProofs(ctx, request.Receiver, seen); err != nil {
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

func verificationReplay(request localsend.VerificationRequest) localsendVerificationReplay {
	return localsendVerificationReplay{Sender: request.Sender, Receiver: request.Receiver, Expires: request.Expires}
}

func (c *Core) localsendVerificationProofs(ctx context.Context, local string) (map[string]localsendVerificationReplay, error) {
	raw, err := c.Store.Meta(ctx, "localsend.verification.replay."+local)
	seen := make(map[string]localsendVerificationReplay)
	if err == nil && raw != "" {
		err = json.Unmarshal([]byte(raw), &seen)
	}
	return seen, err
}

func (c *Core) saveLocalSendVerificationProofs(ctx context.Context, local string, seen map[string]localsendVerificationReplay) error {
	raw, err := json.Marshal(seen)
	if err != nil {
		return err
	}
	return c.Store.SetMeta(ctx, "localsend.verification.replay."+local, string(raw))
}

func (c *Core) localsendSaveOutgoingProof(request localsend.VerificationRequest) error {
	c.localsend.verificationMu.Lock()
	defer c.localsend.verificationMu.Unlock()
	seen, err := c.localsendVerificationProofs(c.ctx, request.Sender)
	if err != nil {
		return err
	}
	now, outgoing := time.Now().Unix(), 0
	for k, entry := range seen {
		if entry.Expires <= now {
			delete(seen, k)
		} else if entry.Sender == request.Sender {
			outgoing++
		}
	}
	if outgoing >= localsendVerificationLimit {
		return localsend.ErrVerificationRateLimited
	}
	seen[localsendVerificationID(request)] = verificationReplay(request)
	return c.saveLocalSendVerificationProofs(c.ctx, request.Sender, seen)
}

type localsendTrustParams struct {
	localsendVerificationParams
	ItemID int64  `json:"item_id"`
	Alias  string `json:"alias"`
	Token  string `json:"comparison_token"`
}

type localsendTrustResult struct {
	Alias            string `json:"alias,omitempty"`
	Saved            bool   `json:"saved"`
	Token            string `json:"comparison_token,omitempty"`
	LocalFingerprint string `json:"local_fingerprint,omitempty"`
	PeerFingerprint  string `json:"peer_fingerprint,omitempty"`
}

type localSendComparison struct {
	scope            localsendVerificationParams
	itemID           int64
	alias            string
	localFingerprint string
	peerFingerprint  string
	expires          int64
}

func (l *localsendRuntime) rememberComparison(p localsendTrustParams, alias, local, peer string, expires int64) (string, error) {
	l.verificationMu.Lock()
	defer l.verificationMu.Unlock()
	now := time.Now().Unix()
	if l.comparisons == nil {
		l.comparisons = make(map[string]localSendComparison)
	}
	for key, comparison := range l.comparisons {
		if comparison.expires <= now || (comparison.scope == p.localsendVerificationParams && comparison.itemID == p.ItemID) {
			delete(l.comparisons, key)
		}
	}
	if len(l.comparisons) >= localsendVerificationLimit {
		return "", localsend.ErrVerificationRateLimited
	}
	token := randomHex(16)
	l.comparisons[token] = localSendComparison{
		scope: p.localsendVerificationParams, itemID: p.ItemID, alias: alias,
		localFingerprint: local, peerFingerprint: peer, expires: min(expires, now+60),
	}
	return token, nil
}

func (l *localsendRuntime) takeComparison(p localsendTrustParams, local, peer string) bool {
	l.verificationMu.Lock()
	defer l.verificationMu.Unlock()
	comparison, ok := l.comparisons[p.Token]
	if !ok || comparison.expires <= time.Now().Unix() ||
		comparison.scope != p.localsendVerificationParams || comparison.itemID != p.ItemID ||
		comparison.alias != p.Alias || comparison.localFingerprint != local || comparison.peerFingerprint != peer {
		return false
	}
	delete(l.comparisons, p.Token)
	return true
}

func (c *Core) localsendTrustAction(p localsendTrustParams, action string) (*localsendTrustResult, error) {
	conv, err := c.localsendVerificationConversation(p.localsendVerificationParams)
	if err != nil {
		return nil, err
	}
	if conv.AccountID == "" {
		return nil, errors.New("LocalSend conversation unavailable")
	}
	l := &c.localsend
	l.mu.Lock()
	id, err := c.localsendIdentityLocked(false)
	running := l.peer
	l.mu.Unlock()
	if err != nil || id == nil {
		return nil, errors.New("LocalSend account unavailable")
	}
	local := id.Fingerprint()
	peerFP, ok := strings.CutPrefix(conv.NativeID, conv.AccountID+"/dev/")
	if !ok || conv.AccountID != localsend.AccountID(local) {
		return nil, errors.New("LocalSend device unavailable")
	}
	accounts, err := c.Store.ListAccountsByNetwork(c.ctx, localsend.Network)
	if err != nil {
		return nil, err
	}
	if len(accounts) != 1 || accounts[0].ID != conv.AccountID || accounts[0].LoginID != local {
		return nil, errors.New("LocalSend account unavailable")
	}
	saved, err := c.Store.LocalSendTrust(c.ctx, local, peerFP)
	if err != nil {
		return nil, err
	}
	if action == "localsend.verification_trust" {
		return &localsendTrustResult{Alias: saved, Saved: saved != ""}, nil
	}
	if action == "localsend.revoke_verification" {
		if err = c.Store.SetLocalSendTrust(c.ctx, local, peerFP, ""); err != nil {
			return nil, err
		}
		c.localsendTrustChanged(conv.ID, false)
		return &localsendTrustResult{}, nil
	}
	direct := action == "localsend.compare_device" || action == "localsend.mark_verified" && p.ItemID == 0
	expires := time.Now().Add(time.Minute).Unix()
	if direct {
		if p.ItemID != 0 {
			return nil, errors.New("Use the verification card to compare a request")
		}
	} else {
		expires, err = c.localsendComparisonProof(p.ItemID, conv, local, peerFP)
		if err != nil {
			return nil, err
		}
	}
	if running == nil {
		return nil, errors.New("LocalSend is off")
	}
	device, nearby := running.Device(peerFP)
	if !nearby {
		return nil, errors.New("No current route to this device. Keep LocalSend open on both devices and refresh Nearby")
	}
	if device.Protocol != "https" {
		return nil, errors.New("This device uses HTTP. Turn on encryption on that device and refresh Nearby")
	}
	identity, err := running.VerificationIdentity(c.ctx, device)
	if err != nil {
		return nil, localSendComparisonError(err)
	}
	if !localsend.SameFingerprint(identity.Fingerprint, peerFP) {
		return nil, localSendComparisonError(localsend.ErrFingerprint)
	}
	alias := identity.Alias
	if expires <= time.Now().Unix() {
		return nil, errors.New("This verification request expired")
	}
	if action == "localsend.compare_verification" || action == "localsend.compare_device" {
		token, err := l.rememberComparison(p, alias, local, identity.Fingerprint, expires)
		if err != nil {
			return nil, err
		}
		return &localsendTrustResult{
			Alias: alias, Saved: saved != "", Token: token,
			LocalFingerprint: local, PeerFingerprint: identity.Fingerprint,
		}, nil
	}
	if p.Alias != alias {
		return nil, errors.New("The authenticated device alias changed. Compare again")
	}
	if !l.takeComparison(p, local, identity.Fingerprint) {
		return nil, errors.New("Compare the device fingerprints again before marking verified")
	}
	l.mu.Lock()
	if l.peer != running {
		l.mu.Unlock()
		return nil, errors.New("LocalSend changed during verification")
	}
	err = c.Store.SetLocalSendTrust(c.ctx, local, peerFP, alias)
	l.mu.Unlock()
	if err != nil {
		return nil, err
	}
	c.localsendTrustChanged(conv.ID, true)
	return &localsendTrustResult{Alias: alias, Saved: true}, nil
}

func localSendComparisonError(err error) error {
	var networkErr net.Error
	var responseErr *localsend.StatusError
	switch {
	case errors.Is(err, localsend.ErrFingerprint):
		return errors.New("The device presented a different certificate. Refresh Nearby and open the device with its current fingerprint")
	case errors.Is(err, localsend.ErrVerificationCertificateTime):
		return errors.New("The device’s certificate has expired or is not valid yet")
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &networkErr) && networkErr.Timeout():
		return errors.New("The verification probe timed out. Keep LocalSend open on both devices and try again")
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.EHOSTUNREACH),
		errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTDOWN):
		return errors.New("This device is listed nearby, but its LocalSend server is unreachable")
	case errors.Is(err, localsend.ErrVerificationUnsupported):
		return errors.New("The nearby entry does not have a SHA-256 certificate fingerprint")
	case errors.Is(err, localsend.ErrVerificationResponse), errors.As(err, &responseErr):
		return errors.New("The nearby device did not return valid LocalSend information")
	default:
		return errors.New("Could not check the nearby device’s identity. Try again")
	}
}

func (c *Core) localsendTrustChanged(conversationID int64, saved bool) {
	c.markPeopleDirty()
	c.publish(map[string]any{"type": "localsend.verification_changed", "conversation_id": conversationID, "saved": saved})
}

func (c *Core) localsendComparisonProof(itemID int64, conv *store.Conversation, local, peer string) (int64, error) {
	unavailable := errors.New("A current authenticated verification request is required")
	item, err := c.Store.GetItem(c.ctx, itemID)
	if err != nil {
		return 0, err
	}
	if item == nil || item.Redacted || item.ConversationID != conv.ID || item.AccountID != conv.AccountID {
		return 0, unavailable
	}
	proofID, ok := strings.CutPrefix(item.NativeID, conv.AccountID+"/verification/")
	var card struct {
		Type     string `json:"msgtype"`
		Sender   string `json:"sender_fingerprint"`
		Receiver string `json:"receiver_fingerprint"`
		Expires  int64  `json:"expires"`
	}
	if !ok || json.Unmarshal(item.Payload, &card) != nil || card.Type != localsendVerificationMsgType {
		return 0, unavailable
	}
	sender, receiver := peer, local
	if item.FromMe {
		sender, receiver = local, peer
	}
	if card.Sender != sender || card.Receiver != receiver || card.Expires <= time.Now().Unix() {
		return 0, unavailable
	}
	proofs, err := c.localsendVerificationProofs(c.ctx, local)
	if err != nil {
		return 0, err
	}
	proof, ok := proofs[proofID]
	if !ok || proof.Sender != sender || proof.Expires != card.Expires ||
		(proof.Receiver != receiver && (item.FromMe || proof.Receiver != "")) {
		return 0, unavailable
	}
	return proof.Expires, nil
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
