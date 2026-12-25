package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"most/core/devicesync"
	"most/core/otp"
	"most/core/sources/androidsms"
	"most/core/store"

	gmessages "go.mau.fi/mautrix-gmessages/pkg/connector"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"
)

const desktopSMSCodeFreshness = 45 * time.Second
const desktopSMSCodeGrantLifetime = 4 * time.Second
const desktopSMSCodeGrantLimit = 16

func (c *Core) queueDeviceSyncLiveText(it *store.Item, observedAt int64, code bool) {
	if c.deviceSync != nil && !it.FromMe && it.Kind == "message" && it.RelationType == "" && it.BlobRef == "" &&
		devicesync.LiveTextFresh(it.TS, c.now(), devicesync.LiveTextLifetime) {
		c.deviceSync.QueueLiveText(devicesync.LiveTextRef{ItemID: it.ID, ObservedAt: observedAt, Code: code})
	}
}

func (c *Core) exportDeviceSyncLiveText(ctx context.Context, ref devicesync.LiveTextRef) (*devicesync.LiveText[store.DeviceSyncChange], error) {
	generation, change, err := c.Store.DeviceSyncExportLiveSMS(ctx, ref.ItemID)
	now := c.now()
	if err != nil || generation == "" || !devicesync.LiveTextFresh(change.Timestamp, now, devicesync.LiveTextLifetime) {
		return nil, err
	}
	text := &devicesync.LiveText[store.DeviceSyncChange]{Generation: generation, Change: change, ObservedAt: ref.ObservedAt}
	if !ref.Code || change.ChatKind != "dm" || !freshDesktopSMSCode(change.Timestamp, ref.ObservedAt, now) {
		return text, nil
	}
	item, err := c.reads.GetItem(ctx, ref.ItemID)
	if err != nil || item == nil || item.TS != change.Timestamp || messageBody(item.Payload) != change.Body {
		return text, nil
	}
	conv, err := c.reads.GetConversation(ctx, item.ConversationID)
	if err != nil || conv == nil || !c.smsCodeLocalScope(ctx, conv, now) {
		return text, nil
	}
	if conv.Network == "gmessages" {
		room, err := c.directBridgeRoute(conv)
		if err != nil {
			return text, nil
		}
		meta, ok := room.portal.Metadata.(*gmessages.PortalMetadata)
		if !ok || meta == nil || meta.Type != gmproto.ConversationType_SMS || meta.ForceRCS {
			return text, nil
		}
	} else {
		status, err := androidsms.State(ctx, c.Store)
		if err != nil || !status.Active || !c.smsLivePermission.Load() {
			return text, nil
		}
	}
	src := c.otpSourceOf(ctx, item, conv)
	code := otp.Score(src.in)
	text.Code = c.smsCodeAllowed(ctx, false, src, code) && desktopSMSCodeExpiry(item.TS, code) > now.UnixMilli()
	return text, nil
}

func freshDesktopSMSCode(timestamp, observedAt int64, now time.Time) bool {
	return devicesync.LiveTextFresh(timestamp, now, desktopSMSCodeFreshness) &&
		devicesync.LiveTextFresh(observedAt, now, desktopSMSCodeFreshness)
}

func desktopSMSCodeExpiry(timestamp int64, code *otp.Code) int64 {
	expiry := otpDefaultExpiry
	if code.ExpiresIn > 0 {
		expiry = min(expiry, time.Duration(code.ExpiresIn)*time.Second)
	}
	return time.UnixMilli(timestamp).Add(expiry).UnixMilli()
}

func (c *Core) smsCodeAllowed(ctx context.Context, requireAutoCopy bool, src *otpSource, code *otp.Code) bool {
	c.mu.Lock()
	enabled := !c.settings.OTPOff && !c.settings.Incognito && (!requireAutoCopy || c.settings.OTPAutoCopy)
	c.mu.Unlock()
	if !enabled || code == nil || code.Confidence != otp.High || code.TelegramLogin {
		return false
	}
	rules, err := c.Store.OTPRules(ctx)
	return err == nil && src.ruled(rules) == nil
}

func (c *Core) smsCodeLocalScope(ctx context.Context, conv *store.Conversation, now time.Time) bool {
	if conv.Kind != "dm" || conv.Muted || conv.Archived || conv.Request || c.accountMuted(ctx, conv.AccountID) ||
		c.desktopPreviewIncognito(ctx, c.reads, conv) {
		return false
	}
	prefs, err := c.reads.Prefs(ctx, "")
	active := prefs["profile.active"]
	if err != nil || (active != "" && active != store.GlobalProfile && active != store.EverythingProfile) {
		return false
	}
	delivery, membership, err := c.deliveryOf(ctx, conv, now, false)
	if err != nil || membership == nil || delivery.ProfileID != store.GlobalProfile ||
		!membership.In(conv, store.GlobalProfile) || len(membership.Claims(conv, true)) != 0 ||
		membership.Assigned(store.ThreadIDOf(conv)) != "" || membership.Excluded(store.ThreadIDOf(conv), store.GlobalProfile) {
		return false
	}
	return delivery.Level >= store.LevelSummary
}

func (c *Core) receiveDeviceSyncLiveText(ctx context.Context, peer string, text devicesync.LiveText[store.DeviceSyncChange]) error {
	now := c.now()
	if !devicesync.LiveTextFresh(text.Change.Timestamp, now, devicesync.LiveTextLifetime) || c.receiptPolicy().Incognito {
		return nil
	}
	result, err := c.Store.DeviceSyncApplyLiveSMS(ctx, peer, text.Generation, text.Change,
		now.UnixMilli(), now.Add(-2*devicesync.LiveTextLifetime).UnixMilli(),
		text.Code && text.Change.ChatKind == "dm" && freshDesktopSMSCode(text.Change.Timestamp, text.ObservedAt, now))
	if err != nil || result.ItemID == 0 {
		return err
	}
	if result.Inserted {
		c.publish(map[string]any{"type": "hub.changed"})
		c.publish(map[string]any{"type": "devicesync.history.changed", "peer_id": peer, "conversation_id": result.ConversationID})
	}
	if result.CodeReady {
		c.offerDesktopSMSCode(peer, result, sha256.Sum256([]byte(text.Change.Body)), text.ObservedAt, now)
	}
	return nil
}

type desktopSMSCodeGrant struct {
	peer       string
	item       store.DeviceSyncLiveSMS
	bodyDigest [sha256.Size]byte
	observedAt int64
	expires    time.Time
}

type desktopSMSCodeGrants struct {
	sync.Mutex
	pending map[string]desktopSMSCodeGrant
}

func (c *Core) offerDesktopSMSCode(peer string, item store.DeviceSyncLiveSMS, bodyDigest [sha256.Size]byte, observedAt int64, now time.Time) {
	c.mu.Lock()
	enabled := c.settings.OTPAutoCopy && !c.settings.OTPOff && !c.settings.Incognito
	c.mu.Unlock()
	if !enabled {
		return
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return
	}
	token := hex.EncodeToString(random[:])
	grants := &c.desktopSMSCodeGrants
	grants.Lock()
	if grants.pending == nil {
		grants.pending = make(map[string]desktopSMSCodeGrant)
	}
	for token, grant := range grants.pending {
		if !grant.expires.After(now) {
			delete(grants.pending, token)
		}
	}
	if len(grants.pending) >= desktopSMSCodeGrantLimit {
		grants.Unlock()
		return
	}
	grants.pending[token] = desktopSMSCodeGrant{peer, item, bodyDigest, observedAt, now.Add(desktopSMSCodeGrantLifetime)}
	grants.Unlock()
	// This is handled exclusively by the native host. The event has no message or code.
	c.publish(map[string]any{"type": "desktop.sms_code_ready", "token": token})
}

type DesktopSMSCode struct {
	Code      string `json:"code"`
	ExpiresAt int64  `json:"expires_at"`
	MessageTS int64  `json:"message_ts"`
}

// ConsumeDesktopSMSCode is exposed only through the private native host ABI.
func (c *Core) ConsumeDesktopSMSCode(token string) *DesktopSMSCode {
	grants := &c.desktopSMSCodeGrants
	grants.Lock()
	grant, ok := grants.pending[token]
	delete(grants.pending, token)
	grants.Unlock()
	now := c.now()
	if !ok || !c.cfg.MacHost || !grant.expires.After(now) || c.deviceSync == nil ||
		!c.deviceSync.LiveTextAuthorized(grant.peer) {
		return nil
	}
	ctx := c.ctx
	item, err := c.reads.GetItem(ctx, grant.item.ItemID)
	if err != nil || item == nil || item.FromMe || item.ConversationID != grant.item.ConversationID ||
		!freshDesktopSMSCode(item.TS, grant.observedAt, now) || !strings.HasPrefix(item.AccountID, "device-sync:") {
		return nil
	}
	conv, err := c.reads.GetConversation(ctx, grant.item.ConversationID)
	if err != nil || conv == nil || conv.AccountID != item.AccountID ||
		(conv.Network != "androidsms" && conv.Network != "gmessages") || !c.smsCodeLocalScope(ctx, conv, now) {
		return nil
	}
	var payload struct {
		Body   string `json:"body"`
		Sender string `json:"archive_sender"`
	}
	if json.Unmarshal(item.Payload, &payload) != nil || sha256.Sum256([]byte(payload.Body)) != grant.bodyDigest {
		return nil
	}
	sender := strings.ToLower(strings.TrimSpace(payload.Sender))
	src := &otpSource{chat: conv.NativeID, sender: sender, in: otp.Input{
		Network: conv.Network, Title: conv.Title, Text: payload.Body, SenderName: payload.Sender, Sender: sender,
	}}
	code := otp.Score(src.in)
	if !c.smsCodeAllowed(ctx, true, src, code) || !c.deviceSync.LiveTextAuthorized(grant.peer) {
		return nil
	}
	expires := desktopSMSCodeExpiry(item.TS, code)
	if expires <= c.now().UnixMilli() {
		return nil
	}
	return &DesktopSMSCode{Code: code.Value, ExpiresAt: expires, MessageTS: item.TS}
}
