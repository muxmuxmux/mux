package api

import (
	"encoding/json"
	"errors"
	"time"

	"maunium.net/go/mautrix/id"

	"most/core/localmx"
	"most/core/store"
)

// The receipt policy (chat-networks.md "Incognito"): whether opening a chat marks it read, whether a
// read receipt goes to the network, and whether typing is sent.

// ReceiptMode is how a chat treats read receipts.
type ReceiptMode string

const (
	ModeNormal ReceiptMode = "normal" // opening marks read and sends the receipt
	ModeNever  ReceiptMode = "never"  // opening marks read here only; receipts and typing never go
	ModeManual ReceiptMode = "manual" // opening leaves it unread; Mark as read marks and sends
)

func validMode(m string) bool {
	return m == string(ModeNormal) || m == string(ModeNever) || m == string(ModeManual)
}

// receiptPrefScope is the most_pref scope of per-chat overrides, keyed by the chat's thread key.
const receiptPrefScope = "receipts"

// Per-chat overrides.
const (
	OverrideAlways = "always"
	OverrideNever  = "never"
)

// ReceiptPolicy is the user's setting, kept in the core's settings.
type ReceiptPolicy struct {
	// Incognito is the hub's quick toggle: on applies Chosen, off is Normal.
	Incognito bool
	// Chosen is the mode the toggle turns on: never or manual.
	Chosen ReceiptMode
	// TypingOff stops typing notifications in every mode.
	TypingOff bool
	// Networks are per-network modes that replace the global one.
	Networks map[string]ReceiptMode
}

// Global is the mode chats follow when neither their network nor the chat says otherwise.
func (p ReceiptPolicy) Global() ReceiptMode {
	if !p.Incognito {
		return ModeNormal
	}
	if p.Chosen == ModeManual {
		return ModeManual
	}
	return ModeNever
}

// ModeFor is the effective mode of one chat: its own override, then its network's mode, then the
// global one. "Always send receipts here" is Normal; "Never" is Incognito.
func (p ReceiptPolicy) ModeFor(network, override string) ReceiptMode {
	switch override {
	case OverrideAlways:
		return ModeNormal
	case OverrideNever:
		return ModeNever
	}
	if m, ok := p.Networks[network]; ok && validMode(string(m)) {
		return m
	}
	return p.Global()
}

// ReadDecision is what marking a chat read does.
type ReadDecision struct {
	MarkLocal   bool // clear the unread count (and mark email seen)
	SendReceipt bool // tell the network
}

// DecideRead decides what marking read does in a mode. auto is true when the chat was merely opened;
// false when the user asked (Mark as read, a notification's Mark read).
func DecideRead(mode ReceiptMode, auto bool) ReadDecision {
	switch mode {
	case ModeNever:
		return ReadDecision{MarkLocal: true}
	case ModeManual:
		if auto {
			return ReadDecision{}
		}
		return ReadDecision{MarkLocal: true, SendReceipt: true}
	default:
		return ReadDecision{MarkLocal: true, SendReceipt: true}
	}
}

// TypingAllowed reports whether typing goes out in a mode.
func (p ReceiptPolicy) TypingAllowed(mode ReceiptMode) bool {
	return !p.TypingOff && mode != ModeNever
}

func (c *Core) receiptPolicy() ReceiptPolicy {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := ReceiptPolicy{Incognito: c.settings.Incognito, Chosen: ReceiptMode(c.settings.ReceiptMode), TypingOff: c.settings.TypingOff,
		Networks: map[string]ReceiptMode{}}
	for n, m := range c.settings.NetworkReceiptModes {
		p.Networks[n] = ReceiptMode(m)
	}
	return p
}

// chatOverride is a chat's own receipt choice, or "".
func (c *Core) chatOverride(convID int64) string {
	key, err := c.Store.ConversationKey(c.ctx, convID)
	if err != nil {
		return ""
	}
	prefs, err := c.Store.Prefs(c.ctx, receiptPrefScope)
	if err != nil {
		return ""
	}
	return prefs[key]
}

// chatMode is the effective receipt mode of a conversation.
func (c *Core) chatMode(conv *store.Conversation) ReceiptMode {
	// Reading a pending message request sends no receipt and no typing (requests.md).
	if conv.Request {
		return ModeNever
	}
	return c.receiptPolicy().ModeFor(conv.Network, c.chatOverride(conv.ID))
}

func (c *Core) setChatOverride(convID int64, value string) error {
	if value != "" && value != OverrideAlways && value != OverrideNever {
		return errors.New("override is always, never or empty")
	}
	key, err := c.Store.ConversationKey(c.ctx, convID)
	if err != nil {
		return err
	}
	if err = c.Store.SetPref(c.ctx, receiptPrefScope, key, value); err != nil {
		return err
	}
	(*sink)(c).ConversationChanged(c.ctx, convID)
	return nil
}

// sendReceiptNow is the banner's "Send read receipt": an explicit tap that overrides the chat's
// mode, Incognito included, once. The chat counts as read too. The receipt is for the newest message
// someone else sent and reaches the network before this returns, so every reason it did not go out
// is an error the banner shows.
func (c *Core) sendReceiptNow(convID int64) error {
	conv, err := c.Store.GetConversation(c.ctx, convID)
	if err != nil {
		return err
	} else if conv == nil {
		return errors.New("no such conversation")
	}
	if err = c.markReadLocally(conv); err != nil {
		return err
	}
	if c.cfg.SendReadReceipts != nil && !*c.cfg.SendReadReceipts {
		return errors.New("read receipts are turned off in the core's config")
	}
	if bitchatConversation(conv) {
		c.bitchatMarkRead(conv)
		return nil
	}
	latest, ts, err := c.Store.LatestIncomingItem(c.ctx, convID)
	if err != nil {
		return err
	} else if latest == "" {
		return errors.New("no message from them to send a read receipt for")
	}
	if c.receiptHook != nil {
		c.receiptHook(convID)
	}
	if c.explicitReceipt != nil {
		return c.explicitReceipt(conv, latest)
	}
	r, err := c.chatRoom(convID)
	if err != nil {
		return err
	} else if r.portal == nil {
		return errors.New("this chat is not bridged")
	}
	if err = localmx.SendReadReceipt(c.ctx, r.portal, id.EventID(latest), time.UnixMilli(ts)); err != nil {
		c.log.Warn().Err(err).Int64("conversation_id", convID).Str("network", conv.Network).Msg("Explicit read receipt failed")
		return err
	}
	c.log.Info().Int64("conversation_id", convID).Str("network", conv.Network).Msg("Sent explicit read receipt")
	return nil
}

// mayFetchLinkPreviews is whether the app may fetch a link's page for this chat: the setting is on,
// the chat's mode is Normal, and it is not a Bitchat chat (chat-networks.md "Link previews").
func (c *Core) mayFetchLinkPreviews(conv *store.Conversation, mode ReceiptMode) bool {
	c.mu.Lock()
	on := c.settings.FetchLinkPreviews
	c.mu.Unlock()
	return on && mode == ModeNormal && !bitchatConversation(conv)
}

// privacyView is the privacy configuration as the UI reads it.
func (c *Core) privacyView() map[string]any {
	keepDeleted, _ := c.Store.KeepDeletedMessages(c.ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	chosen := c.settings.ReceiptMode
	if chosen != string(ModeManual) {
		chosen = string(ModeNever)
	}
	nets := map[string]string{}
	for n, m := range c.settings.NetworkReceiptModes {
		nets[n] = m
	}
	return map[string]any{
		"incognito": c.settings.Incognito, "receipt_mode": chosen, "send_typing": !c.settings.TypingOff,
		"network_receipt_modes": nets, "receipt_banner": !c.settings.HideReceiptBanner,
		"link_previews": c.settings.FetchLinkPreviews,
		"otp_codes":     !c.settings.OTPOff, "otp_auto_copy": c.settings.OTPAutoCopy,
		"keep_deleted_messages": keepDeleted,
	}
}

// setPrivacy changes the fields that are set.
func (c *Core) setPrivacy(p privacyParams) error {
	if p.ReceiptMode != nil && *p.ReceiptMode != string(ModeNever) && *p.ReceiptMode != string(ModeManual) && *p.ReceiptMode != string(ModeNormal) {
		return errors.New("receipt_mode is normal, never or manual")
	}
	for n, m := range p.NetworkReceiptModes {
		if m != "" && !validMode(m) {
			return errors.New("bad mode for " + n)
		}
	}
	c.mu.Lock()
	if p.ReceiptMode != nil {
		// Normal turns the toggle off; Incognito and Manual become the chosen mode and turn it on.
		if *p.ReceiptMode == string(ModeNormal) {
			c.settings.Incognito = false
		} else {
			c.settings.ReceiptMode = *p.ReceiptMode
			c.settings.Incognito = true
		}
	}
	if p.Incognito != nil {
		c.settings.Incognito = *p.Incognito
	}
	if p.SendTyping != nil {
		c.settings.TypingOff = !*p.SendTyping
	}
	if p.ReceiptBanner != nil {
		c.settings.HideReceiptBanner = !*p.ReceiptBanner
	}
	if p.LinkPreviews != nil {
		c.settings.FetchLinkPreviews = *p.LinkPreviews
	}
	if p.OTPCodes != nil {
		c.settings.OTPOff = !*p.OTPCodes
	}
	if p.OTPAutoCopy != nil {
		c.settings.OTPAutoCopy = *p.OTPAutoCopy
	}
	if p.NetworkReceiptModes != nil {
		if c.settings.NetworkReceiptModes == nil {
			c.settings.NetworkReceiptModes = map[string]string{}
		}
		for n, m := range p.NetworkReceiptModes {
			if m == "" {
				delete(c.settings.NetworkReceiptModes, n)
			} else {
				c.settings.NetworkReceiptModes[n] = m
			}
		}
	}
	err := c.saveSettings()
	c.mu.Unlock()
	if err != nil {
		return err
	}
	if p.KeepDeletedMessages != nil {
		if err = c.Store.SetKeepDeletedMessages(c.ctx, *p.KeepDeletedMessages); err != nil {
			return err
		}
	}
	c.publish(map[string]any{"type": "settings.changed", "settings": c.settingsView()})
	return nil
}

type privacyParams struct {
	Incognito           *bool             `json:"incognito"`
	ReceiptMode         *string           `json:"receipt_mode"`
	SendTyping          *bool             `json:"send_typing"`
	ReceiptBanner       *bool             `json:"receipt_banner"`
	LinkPreviews        *bool             `json:"link_previews"`
	OTPCodes            *bool             `json:"otp_codes"`
	OTPAutoCopy         *bool             `json:"otp_auto_copy"`
	KeepDeletedMessages *bool             `json:"keep_deleted_messages"`
	NetworkReceiptModes map[string]string `json:"network_receipt_modes"`
}

// handleReceipts routes the receipt-policy methods; ok is false for any other method.
func (c *Core) handleReceipts(method string, params json.RawMessage) (result any, ok bool, err error) {
	switch method {
	case "settings.set_privacy":
		p, err := parse[privacyParams](params)
		if err != nil {
			return nil, true, err
		}
		if err = c.setPrivacy(p); err != nil {
			return nil, true, err
		}
		return c.settingsView(), true, nil
	case "chat.set_receipts", "channel.send_receipt":
		p, err := parse[struct {
			ConversationID int64  `json:"conversation_id"`
			Value          string `json:"value"`
		}](params)
		if err != nil {
			return nil, true, err
		}
		if method == "channel.send_receipt" {
			return nil, true, c.sendReceiptNow(p.ConversationID)
		}
		return nil, true, c.setChatOverride(p.ConversationID, p.Value)
	}
	return nil, false, nil
}
