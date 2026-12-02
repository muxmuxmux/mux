package api

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"most/core/sources/calllog"
	"most/core/store"
)

// The phone's call history (phone.md): the platform reads CallLog.Calls and sends its rows here.

const calllogNotifyKey = "notify_missed"

// fullReconcileEvery is how often the platform sends the whole call log, so deleted calls go.
const fullReconcileEvery = 7 * 24 * time.Hour

func (c *Core) calllogNotify() bool {
	v, _ := c.Store.SourceState(c.ctx, calllog.AccountID, calllogNotifyKey)
	return v == "1"
}

func (c *Core) handleCallLog(method string, params json.RawMessage) (result any, ok bool, err error) {
	ok = true
	switch method {
	case "calllog.state":
		last, err := calllog.LastID(c.ctx, c.Store)
		if err != nil {
			return nil, ok, err
		}
		lastFull := calllog.LastFull(c.ctx, c.Store)
		fullEvidence, err := c.Store.SourceState(c.ctx, calllog.AccountID, store.CallDiscoveryFull)
		if err != nil {
			return nil, ok, err
		}
		synced, err := c.Store.SourceState(c.ctx, calllog.AccountID, calllog.EvidenceThroughKey)
		if err != nil {
			return nil, ok, err
		}
		evidenceThrough, _ := strconv.ParseInt(synced, 10, 64)
		account, err := c.Store.GetAccount(c.ctx, calllog.AccountID)
		if err != nil {
			return nil, ok, err
		}
		return map[string]any{
			"last_id": last, "last_full": lastFull, "evidence_through": evidenceThrough,
			"full_due":          time.Since(time.UnixMilli(lastFull)) > fullReconcileEvery,
			"evidence_full_due": account == nil || account.State != "CONNECTED" || fullEvidence == "",
			"notify_missed":     c.calllogNotify(),
		}, ok, nil

	case "calllog.sync":
		p, err := parse[struct {
			Region          string         `json:"region"`
			Calls           []calllog.Call `json:"calls"`
			Full            bool           `json:"full"`
			EvidenceThrough int64          `json:"evidence_through"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		res, err := calllog.Sync(c.ctx, calllog.Options{
			Store: c.Store, Sink: (*sink)(c), Region: p.Region, NotifyMissed: c.calllogNotify(), EvidenceThrough: p.EvidenceThrough,
		}, p.Calls, p.Full)
		if err != nil {
			return nil, ok, err
		}
		c.log.Info().Str("network", calllog.Network).Int("rows", len(p.Calls)).Int("added", res.Added).
			Int("removed", res.Removed).Bool("full", p.Full).Msg("Synced phone call history")
		if res.Added > 0 || res.Removed > 0 {
			c.markPeopleDirty()
			c.publish(map[string]any{"type": "hub.changed"})
		}
		c.publishAccount(calllog.AccountID)
		return res, ok, nil

	case "calllog.set_state":
		p, err := parse[struct {
			State   string `json:"state"` // "off", "restricted" or "error"
			Message string `json:"message"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		state, msg := "UNKNOWN_ERROR", p.Message
		switch p.State {
		case "off":
			state, msg = "ACCESS_OFF", "Call history access off"
		case "restricted":
			state, msg = "ACCESS_OFF", "Blocked by Android's restricted settings"
		case "error":
		default:
			return nil, ok, fmt.Errorf("unknown call history state %q", p.State)
		}
		if err = calllog.SetState(c.ctx, c.Store, state, msg); err != nil {
			return nil, ok, err
		}
		c.publishAccount(calllog.AccountID)
		return nil, ok, nil

	case "calllog.put_transcript":
		// A live call transcript (phone.md "Live transcription"), saved on the call's item by its
		// call-log row, which may not be synced yet.
		p, err := parse[struct {
			CallID int64  `json:"call_id"`
			Lang   string `json:"lang"`
			Text   string `json:"text"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		text := strings.TrimSpace(p.Text)
		if p.CallID <= 0 || text == "" {
			return nil, ok, fmt.Errorf("a call and its transcript are required")
		}
		t := store.ItemText{Kind: "transcript", Lang: p.Lang, Text: text, Engine: calllog.LiveTranscriptEngine}
		itemID, err := c.Store.PutItemTextByNative(c.ctx, calllog.NativeID(p.CallID), &t)
		if err != nil {
			return nil, ok, err
		}
		if itemID != 0 {
			if it, err := c.Store.GetItem(c.ctx, itemID); err == nil && it != nil {
				c.publishItemText(it.ConversationID, itemID, t.Kind)
			}
		}
		return map[string]any{"item_id": itemID}, ok, nil

	case "calllog.set_notify":
		p, err := parse[struct {
			On bool `json:"on"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		v := ""
		if p.On {
			v = "1"
		}
		return map[string]any{"notify_missed": p.On}, ok, c.Store.SetSourceState(c.ctx, calllog.AccountID, calllogNotifyKey, v)
	}
	return nil, false, nil
}
