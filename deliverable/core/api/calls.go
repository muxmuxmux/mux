package api

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"most/core/localmx"
	"most/core/networks"
	"most/core/store"
)

// CallDetails goes with a call item in item.added, so the app can ring and hand the call off to the
// network's own app (chat-networks.md and apps.md, "Incoming calls").
type CallDetails struct {
	localmx.CallInfo
	CallerName   string `json:"caller_name,omitempty"`
	CallerAvatar string `json:"caller_avatar,omitempty"`
	PersonID     int64  `json:"person_id,omitempty"`
	// NetworkUserID is the caller's user ID on the network (Telegram and Messenger user IDs).
	NetworkUserID string `json:"network_user_id,omitempty"`
	// Phone is the caller's phone number, E.164, when known (WhatsApp deep links).
	Phone string `json:"phone,omitempty"`
	// AccountID and AccountLabel name the account the call came to, for the alert and the
	// timeline (chat-networks.md "Incoming calls"): the user's label, else the network's name for it.
	AccountID    string `json:"account_id,omitempty"`
	AccountLabel string `json:"account_label,omitempty"`
	// Alert is whether a ringing call raises the incoming-call alert: the global switch and the
	// account's are on and the call is someone else's.
	Alert bool `json:"alert,omitempty"`
}

// callAlertsKey holds "off" when the global incoming-call alerts switch is off; on by default.
const callAlertsKey = "calls.alerts"

func (c *Core) callAlertsOn(ctx context.Context) bool {
	v, _ := c.Store.Meta(ctx, callAlertsKey)
	return v != "off"
}

// callAlertFor reports whether a ringing call on this account alerts: both switches are on.
func (c *Core) callAlertFor(ctx context.Context, accountID string) bool {
	return c.callAlertsOn(ctx) && !c.accountPrefs(ctx, accountID).CallAlertsOff
}

// handleCalls answers calls.settings and calls.set_settings, the global incoming-call alerts switch.
func (c *Core) handleCalls(method string, params json.RawMessage) (result any, ok bool, err error) {
	switch method {
	case "calls.settings":
		return map[string]any{"alerts": c.callAlertsOn(c.ctx)}, true, nil
	case "calls.set_settings":
		p, err := parse[struct {
			Alerts *bool `json:"alerts"`
		}](params)
		if err != nil {
			return nil, true, err
		}
		if p.Alerts != nil {
			v := "on"
			if !*p.Alerts {
				v = "off"
			}
			if err := c.Store.SetMeta(c.ctx, callAlertsKey, v); err != nil {
				return nil, true, err
			}
		}
		return map[string]any{"alerts": c.callAlertsOn(c.ctx)}, true, nil
	}
	return nil, false, nil
}

// ringWindow is how long after a WhatsApp ring a CallTerminate still belongs to it.
const ringWindow = 2 * time.Minute

type pendingRing struct {
	convID   int64
	itemID   int64
	sender   *int64
	callType string
	ts       time.Time
	accepted bool
}

type callTracker struct {
	mu    sync.Mutex
	rings map[string]*pendingRing // by account ID
}

func (c *Core) callDetails(ctx context.Context, it *store.Item, conv *store.Conversation) *CallDetails {
	info := localmx.CallInfoOf(it.EventType, it.Payload)
	if info == nil {
		return nil
	}
	d := &CallDetails{CallInfo: *info, CallerName: it.SenderName, AccountID: it.AccountID}
	if acc, err := c.Store.GetAccount(ctx, it.AccountID); err == nil && acc != nil {
		d.AccountLabel = strings.TrimSpace(c.accountPrefs(ctx, acc.ID).Label)
		if d.AccountLabel == "" {
			d.AccountLabel = acc.RemoteName
		}
	}
	d.Alert = d.State == "ringing" && !it.FromMe && c.callAlertFor(ctx, it.AccountID)
	if conv != nil && conv.Kind != "dm" {
		d.CallerName = conv.Title
	}
	if it.SenderIdentityID == nil {
		return d
	}
	identityID := *it.SenderIdentityID
	if ident, err := c.Store.GetIdentity(ctx, identityID); err == nil && ident != nil {
		d.NetworkUserID = ident.NativeID
		if d.CallerName == "" {
			d.CallerName = ident.DisplayName
		}
		d.CallerAvatar = ident.Avatar
	}
	if keys, err := c.Store.IdentityKeys(ctx, identityID); err == nil {
		for _, k := range keys {
			if k[0] == "phone" && d.Phone == "" {
				d.Phone = k[1]
			}
		}
	}
	var personID int64
	if err := c.Store.DB.QueryRowContext(ctx, `SELECT person_id FROM most_person_identity WHERE identity_id = ?`, identityID).Scan(&personID); err == nil {
		d.PersonID = personID
		if sums, err := c.people.Summaries(ctx, []int64{personID}); err == nil && sums[personID] != nil {
			s := sums[personID]
			if conv == nil || conv.Kind == "dm" {
				if s.DisplayName != "" {
					d.CallerName = s.DisplayName
				}
				if s.Avatar != "" {
					d.CallerAvatar = s.Avatar
				}
			}
		}
	}
	return d
}

// noteCall keeps track of a WhatsApp ring, so its CallTerminate can become a missed-call item.
func (c *Core) noteCall(it *store.Item, conv *store.Conversation, d *CallDetails) {
	if conv == nil || conv.Network != "whatsapp" || it.FromMe {
		return
	}
	c.calls.mu.Lock()
	defer c.calls.mu.Unlock()
	if c.calls.rings == nil {
		c.calls.rings = map[string]*pendingRing{}
	}
	if d.State == "ringing" {
		c.calls.rings[conv.AccountID] = &pendingRing{
			convID: conv.ID, itemID: it.ID, sender: it.SenderIdentityID, callType: d.Type, ts: time.UnixMilli(it.TS),
		}
	} else {
		delete(c.calls.rings, conv.AccountID)
	}
}

// onCallEvent turns a WhatsApp CallTerminate without CallAccept into a missed-call item.
func (c *Core) onCallEvent(e networks.CallEvent) {
	if e.Login == nil {
		return
	}
	accountID := localmx.AccountID(e.Network, e.Login.ID)
	c.calls.mu.Lock()
	ring := c.calls.rings[accountID]
	if ring == nil || time.Since(ring.ts) > ringWindow {
		delete(c.calls.rings, accountID)
		c.calls.mu.Unlock()
		return
	}
	switch e.Kind {
	case "accept":
		ring.accepted = true
		c.calls.mu.Unlock()
		return
	case "terminate":
		delete(c.calls.rings, accountID)
	default:
		c.calls.mu.Unlock()
		return
	}
	c.calls.mu.Unlock()
	c.log.Info().Str("network", e.Network).Str("reason", e.Reason).Bool("accepted", ring.accepted).Msg("Call ended")
	state := "missed"
	if ring.accepted {
		state = "ended"
	}
	c.addCallItem(accountID, ring, e.CallID, state, e.TS)
}

func (c *Core) addCallItem(accountID string, ring *pendingRing, callID, state string, ts time.Time) {
	if ts.IsZero() {
		ts = time.Now()
	}
	info := &localmx.CallInfo{State: state, Type: ring.callType}
	summary := localmx.CallSummary(info, "")
	if state == "ended" {
		summary = map[string]string{"voice": "Voice call ended", "video": "Video call ended"}[ring.callType]
	}
	callType := ring.callType
	if callType == "" {
		callType = "voice"
	}
	payload, _ := json.Marshal(map[string]any{
		"msgtype": "m.notice", "body": summary, "most.call_state": state,
		"com.beeper.action_message": map[string]string{"type": "call", "call_type": callType},
	})
	it := &store.Item{
		AccountID: accountID, ConversationID: ring.convID, Kind: "call", NativeID: "most.call." + state + ":" + callID,
		EventType: localmx.CallEventType, SenderIdentityID: ring.sender, TS: ts.UnixMilli(), Summary: summary, Payload: payload,
	}
	inserted, err := c.Store.InsertItem(c.ctx, it, state == "missed")
	if err != nil {
		c.log.Err(err).Msg("Failed to save the call item")
		return
	} else if !inserted {
		return
	}
	if full, err := c.Store.GetItem(c.ctx, it.ID); err == nil && full != nil {
		it = full
	}
	(*sink)(c).ItemAdded(c.ctx, it, state == "missed")
	(*sink)(c).ConversationChanged(c.ctx, ring.convID)
}
