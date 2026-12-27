package api

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"most/core/muxai"
	"most/core/prompts"
	"most/core/store"
	"most/core/toolbroker"
)

const (
	matterOverviewLimit = 16
	matterOverviewBytes = 4096
	matterHistoryLimit  = 10
	matterHistoryBytes  = 4096
)

type matterOverviewRow struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	Status      string `json:"status"`
	Description string `json:"description,omitempty"`
}

func (c *Core) matterOverviewItem(ctx context.Context, call *toolbroker.Call) (muxai.Item, []int64, error) {
	if err := c.checkMatterAccess(ctx, call); err != nil {
		return muxai.Item{}, nil, err
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return muxai.Item{}, nil, err
	}
	rows, err := c.reads.InboxFollowups(ctx, call.Profile, false, "", 0, 0, 100)
	if err != nil {
		return muxai.Item{}, nil, err
	}
	overview := make([]matterOverviewRow, 0, matterOverviewLimit)
	ids := make([]int64, 0, matterOverviewLimit)
	bytes := 2
	for _, row := range rows {
		visible, err := c.followupModelVisible(ctx, members, call.Profile, row)
		if err != nil {
			return muxai.Item{}, nil, err
		}
		if !visible {
			continue
		}
		if _, err := c.matterLinks(ctx, members, call, row); errors.Is(err, store.ErrInboxFollowupMissing) {
			continue
		} else if err != nil {
			return muxai.Item{}, nil, err
		}
		description := strings.TrimSpace(row.Summary)
		if description == "" {
			description = strings.TrimSpace(row.Progress)
		}
		item := matterOverviewRow{ID: row.ID, Title: matterContextText(row.Title, 120),
			Status: row.Status, Description: matterContextText(description, 192)}
		data, err := json.Marshal(item)
		if err != nil {
			return muxai.Item{}, nil, err
		}
		bytes += len(data) + 1
		if bytes > matterOverviewBytes {
			break
		}
		overview = append(overview, item)
		ids = append(ids, row.ID)
		if len(overview) == matterOverviewLimit {
			break
		}
	}
	data, err := json.Marshal(overview)
	if err != nil {
		return muxai.Item{}, nil, err
	}
	text, err := prompts.Render("muxai/interactive/includes/followup-active-index.mustache", map[string]any{"json": string(data)})
	if err != nil {
		return muxai.Item{}, nil, err
	}
	if err := c.checkMatterAccess(ctx, call); err != nil {
		return muxai.Item{}, nil, err
	}
	return muxai.Item{ID: call.SessionID + "_index", Kind: muxai.KindUser, Trust: muxai.TrustQuotedData, Text: text}, ids, nil
}

func matterContextText(value string, limit int) string {
	text, _ := clip(value, limit)
	return text
}

type matterContextEntry struct {
	Sequence int64  `json:"sequence"`
	At       int64  `json:"at"`
	Kind     string `json:"kind"`
	Text     string `json:"text"`
}

func (c *Core) matterContextHistory(ctx context.Context, members *store.Membership, call *toolbroker.Call, row store.InboxFollowup) ([]matterContextEntry, error) {
	_, entries, err := c.reads.InboxFollowupTimeline(ctx, call.Profile, row.ID, row.Revision, 40)
	if err != nil {
		return nil, err
	}
	result := make([]matterContextEntry, 0, matterHistoryLimit)
	bytes := 2
	for _, entry := range entries {
		if call.SessionID != "" && strings.HasPrefix(entry.Operation, call.SessionID+":") {
			continue
		}
		switch entry.Kind {
		case "user", "assistant", "update":
		default:
			continue
		}
		if strings.TrimSpace(entry.Text) == "" {
			continue
		}
		visible, err := c.matterHistoryEntryVisible(ctx, members, call, entry)
		if err != nil {
			return nil, err
		}
		if !visible {
			continue
		}
		item := matterContextEntry{entry.Sequence, entry.TS, entry.Kind, matterContextText(entry.Text, 640)}
		data, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		bytes += len(data) + 1
		if bytes > matterHistoryBytes {
			break
		}
		result = append(result, item)
		if len(result) == matterHistoryLimit {
			break
		}
	}
	slices.Reverse(result)
	return result, nil
}

func (c *Core) matterHistoryEntryVisible(ctx context.Context, members *store.Membership, call *toolbroker.Call, entry store.InboxFollowupEntry) (bool, error) {
	if strings.HasPrefix(entry.Operation, matterPublicBrowserOperation) {
		return false, nil
	}
	for _, link := range entry.Links {
		if link.Anchor == "" {
			return false, nil
		}
		resolved, _, err := c.resolveFollowupLink(ctx, members, call.Profile, link)
		if errors.Is(err, errInboxFollowupSource) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		allowed, err := c.matterLinkAccountAllowed(ctx, members, call, resolved)
		if err != nil || !allowed {
			return false, err
		}
	}
	return true, nil
}

type matterContextTrigger struct {
	ID        int64                `json:"id"`
	Revision  int64                `json:"revision"`
	Kind      string               `json:"kind"`
	Enabled   bool                 `json:"saved_enabled"`
	Execution string               `json:"execution"`
	StartsAt  int64                `json:"starts_at,omitempty"`
	ExpiresAt int64                `json:"expires_at,omitempty"`
	AlarmAt   int64                `json:"alarm_at,omitempty"`
	Matches   []matterContextMatch `json:"match_conditions,omitempty"`
}

type matterContextMatch struct {
	Field string `json:"field"`
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

func (c *Core) matterContextTriggers(ctx context.Context, members *store.Membership, call *toolbroker.Call, id int64) ([]matterContextTrigger, error) {
	triggers, err := c.reads.InboxFollowupTriggers(ctx, call.Profile, id)
	if err != nil {
		return nil, err
	}
	result := make([]matterContextTrigger, 0, 6)
	for _, trigger := range triggers {
		if !c.followupTriggerVisible(ctx, call.Profile, trigger) {
			continue
		}
		if trigger.AccountID != "" {
			account, err := c.reads.GetAccount(ctx, trigger.AccountID)
			if err != nil {
				return nil, err
			}
			if account == nil || !call.AccountAllowed(account.Network, account.ID) {
				continue
			}
		}
		conversationID := trigger.ConversationID
		if trigger.CalendarEventID != 0 {
			event, err := c.reads.AnalyzerUnredactedItem(ctx, trigger.CalendarEventID)
			if err != nil {
				return nil, err
			}
			if event == nil {
				continue
			}
			conversationID = event.ConversationID
		}
		if conversationID != 0 {
			allowed, err := c.matterLinkAccountAllowed(ctx, members, call, store.InboxFollowupLink{ConversationID: conversationID})
			if err != nil {
				return nil, err
			}
			if !allowed {
				continue
			}
		}
		item := matterContextTrigger{ID: trigger.ID, Revision: trigger.Revision, Kind: trigger.Kind, Enabled: trigger.Enabled, Execution: "retired",
			StartsAt: trigger.StartsAt, ExpiresAt: trigger.ExpiresAt, AlarmAt: trigger.AlarmAt}
		for _, field := range []struct {
			name    string
			pattern *store.InboxFollowupPattern
		}{{"from", trigger.From}, {"to", trigger.To}, {"cc", trigger.CC}, {"subject", trigger.Subject}, {"body", trigger.Body}} {
			if field.pattern != nil {
				item.Matches = append(item.Matches, matterContextMatch{field.name, field.pattern.Kind, matterContextText(field.pattern.Value, 96)})
			}
		}
		result = append(result, item)
		if len(result) == cap(result) {
			break
		}
	}
	return result, nil
}

func (c *Core) matterModelDetails(ctx context.Context, members *store.Membership, call *toolbroker.Call, row store.InboxFollowup, links []modelFollowupLink, includeHistory bool) (map[string]any, error) {
	view := modelFollowup(row, nil)
	view["title"] = matterContextText(row.Title, 160)
	view["summary"] = matterContextText(row.Summary, 384)
	view["content"] = matterContextText(row.Content, 768)
	view["progress"] = matterContextText(row.Progress, 384)
	view["next_action"] = matterContextText(row.NextAction, 384)
	view["due_at"] = row.DueTS
	view["links"] = links
	if includeHistory {
		history, err := c.matterContextHistory(ctx, members, call, row)
		if err != nil {
			return nil, err
		}
		triggers, err := c.matterContextTriggers(ctx, members, call, row.ID)
		if err != nil {
			return nil, err
		}
		view["recent_history"], view["saved_triggers"] = history, triggers
	}
	return view, nil
}
