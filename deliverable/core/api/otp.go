package api

import (
	"context"
	"encoding/json"
	"time"

	"most/core/otp"
	"most/core/sources/gmail"
	"most/core/store"
)

// One-time codes (views.md "One-time codes"): a code found in a new incoming message rides on its
// item.added event as "otp", so the app can show it with a Copy button. The code is never logged:
// the event key "otp" is masked by the log redactor, and the log line here names only the item.

// otpFreshness is how old a message may be when it arrives and still offer its code.
const otpFreshness = 15 * time.Minute

// otpDefaultExpiry is how long a code is offered when the message states no validity.
const otpDefaultExpiry = 10 * time.Minute

// otpEvent is the "otp" field of an item.added event.
type otpEvent struct {
	Code       string `json:"code"`
	Display    string `json:"display"`
	Issuer     string `json:"issuer,omitempty"`
	Network    string `json:"network"`
	ExpiresAt  int64  `json:"expires_at"`
	Confidence string `json:"confidence"`
	// AutoCopy is set when the user turned on automatic copying and the code is likely enough;
	// Telegram's own login code is never copied automatically.
	AutoCopy bool `json:"auto_copy,omitempty"`
}

// detectOTP finds a one-time code in a new incoming message, or returns nil.
func (c *Core) detectOTP(ctx context.Context, it *store.Item, conv *store.Conversation, now time.Time) *otpEvent {
	c.mu.Lock()
	off, autoCopy := c.settings.OTPOff, c.settings.OTPAutoCopy
	c.mu.Unlock()
	if off || it.FromMe || (it.Kind != "message" && it.Kind != "email") {
		return nil
	}
	if it.TS < now.Add(-otpFreshness).UnixMilli() {
		return nil
	}
	in := otp.Input{Network: conv.Network, Title: conv.Title, Text: it.Summary, SenderName: it.SenderName}
	if it.SenderIdentityID != nil {
		if ident, err := c.Store.GetIdentity(ctx, *it.SenderIdentityID); err == nil && ident != nil {
			in.Sender = ident.NativeID
			if in.SenderName == "" {
				in.SenderName = ident.DisplayName
			}
		}
	}
	if it.Kind == "email" {
		if p, err := gmail.DecodePayload(it.Payload); err == nil {
			in.Text, in.Subject = p.Text, p.Subject
			if p.From.Addr != "" {
				in.Sender = p.From.Addr
			}
			if p.From.Name != "" {
				in.SenderName = p.From.Name
			}
		}
	} else if body := messageBody(it.Payload); body != "" {
		in.Text = body
	}
	code := otp.Detect(in)
	if code == nil {
		return nil
	}
	expiry := otpDefaultExpiry
	if code.ExpiresIn > 0 {
		expiry = time.Duration(code.ExpiresIn) * time.Second
	}
	expires := time.UnixMilli(it.TS).Add(expiry)
	if !expires.After(now) {
		return nil
	}
	c.log.Info().Int64("item_id", it.ID).Str("network", conv.Network).Str("confidence", code.Confidence).
		Int("length", len(code.Value)).Msg("One-time code detected")
	return &otpEvent{
		Code: code.Value, Display: code.Display, Issuer: code.Issuer, Network: conv.Network,
		ExpiresAt: expires.UnixMilli(), Confidence: code.Confidence,
		AutoCopy: autoCopy && code.Confidence == otp.High && !code.TelegramLogin,
	}
}

// messageBody is a chat message's full text from its Matrix content, which keeps the line breaks
// the one-line summary drops; "" for anything but text.
func messageBody(payload json.RawMessage) string {
	var m struct {
		MsgType string `json:"msgtype"`
		Body    string `json:"body"`
	}
	if json.Unmarshal(payload, &m) != nil {
		return ""
	}
	switch m.MsgType {
	case "m.text", "m.notice", "":
		return m.Body
	}
	return ""
}
