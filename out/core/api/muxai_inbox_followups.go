package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"most/core/muxai"
	"most/core/prompts"
	"most/core/store"
	"most/core/toolbroker"
)

var errMuxFollowupReadPolicy = errors.New("Allow Mux AI to read Matters in its permissions before starting this chat.")

var muxAIInteractiveInstructions = prompts.MustRender("muxai/interactive/request.mustache", map[string]any{"newline": "\n", "calendar_creation_guidance": true})

var muxAITargetedInstructions = prompts.MustRender("muxai/interactive/request.mustache", map[string]any{
	"newline": "\n", "targeted": true, "calendar_creation_guidance": true, "matter_browser_guidance": true,
})

var muxAIMatterBrowserInstructions = prompts.MustRender("muxai/interactive/includes/matter-public-browser.mustache", nil)

var muxAIFollowupInspection = prompts.MustRender("muxai/interactive/includes/followup-inspection.mustache", map[string]any{"newline": "\n", "targeted": true})

func (c *Core) bindFollowupContext(turn *muxai.Turn) {
	turn.Instructions = muxAIInteractiveInstructions
	target, targeted := turn.Session.(*followupTurnSession)
	if targeted {
		turn.Instructions = muxAITargetedInstructions
		turn.ValidateScope = target.checkAccess
	}
	turn.ContextItems = func(ctx context.Context) ([]muxai.Item, error) {
		profile := turn.Principal.Profile
		if !c.muxFollowupContextAllowed() {
			if targeted {
				return nil, errMuxFollowupReadPolicy
			}
			return nil, nil
		}
		if c.receiptPolicy().Incognito || c.checkCompareProfile(ctx, profile) != nil {
			if targeted {
				return nil, store.ErrInboxFollowupMissing
			}
			return nil, nil
		}
		call := &toolbroker.Call{Profile: profile, SessionID: turn.Principal.TurnID, Source: toolbroker.SourceMuxAI,
			Grant: toolbroker.Grant{Profiles: []string{profile}, AllAccounts: true}}
		index, summaryIDs, err := c.matterOverviewItem(ctx, call)
		if err != nil {
			return nil, err
		}
		items := []muxai.Item{index}
		if targeted {
			target.summaryIDs = summaryIDs
			detail, err := c.getScopedFollowup(ctx, profile, target.id)
			if err != nil {
				return nil, err
			}
			links, err := c.followupContextLinks(ctx, nil, profile, detail)
			if err != nil {
				return nil, err
			}
			if len(links) > store.InboxFollowupEntryLinkLimit {
				return nil, errors.New("This Matter has too many sources to retain a scoped chat reply.")
			}
			target.modelRevision, target.modelLinks = detail.Revision, links
			members, err := c.reads.LoadMembership(ctx)
			if err != nil {
				return nil, err
			}
			modelLinks, err := c.matterLinks(ctx, members, call, detail)
			if err != nil {
				return nil, err
			}
			view, err := c.matterModelDetails(ctx, members, call, detail, modelLinks, false)
			if err != nil {
				return nil, err
			}
			view["saved_triggers"], err = c.matterContextTriggers(ctx, members, call, detail.ID)
			if err != nil {
				return nil, err
			}
			data, err := json.Marshal(view)
			if err != nil {
				return nil, err
			}
			detailText, err := prompts.Render("muxai/interactive/includes/followup-selected-detail.mustache", map[string]any{"json": string(data)})
			if err != nil {
				return nil, err
			}
			items = append(items, muxai.Item{ID: turn.Principal.TurnID + "_target", Kind: muxai.KindUser, Trust: muxai.TrustQuotedData, Text: detailText})
		}
		return items, c.checkMatterAccess(ctx, call)
	}
}

func (c *Core) muxFollowupContextAllowed() bool {
	return c.AssistantApprovalPolicy().Decide(toolbroker.GroupRead) == toolbroker.DecisionAllow
}

type modelFollowupLink struct {
	Kind           string `json:"kind"`
	ID             int64  `json:"id"`
	ConversationID int64  `json:"conversation_id,omitempty"`
}

// followupContextLinks resolves a row's links and sources against members, the caller's membership
// snapshot. A nil members loads one when the row has sources.
func (c *Core) followupContextLinks(ctx context.Context, members *store.Membership, profile string, row store.InboxFollowup) ([]store.InboxFollowupLink, error) {
	links := append([]store.InboxFollowupLink(nil), row.Links...)
	if len(row.Sources) == 0 {
		return links, nil
	}
	if members == nil {
		var err error
		if members, err = c.reads.LoadMembership(ctx); err != nil {
			return nil, err
		}
	}
	for _, source := range row.Sources {
		evidence, err := c.followupEvidence(ctx, members, profile, source, true)
		if err != nil {
			return nil, err
		}
		link := store.InboxFollowupLink{Kind: evidence.kind, ID: source.ItemID, ConversationID: source.ConversationID}
		if source.ItemID == 0 {
			link.Kind, link.ID = "chat", source.ConversationID
		}
		anchor, _, err := c.resolveFollowupLink(ctx, members, profile, link)
		if err != nil {
			return nil, err
		}
		links = append(links, anchor)
	}
	return links, nil
}

func modelFollowup(row store.InboxFollowup, authorizedLinks []store.InboxFollowupLink) map[string]any {
	links := make([]modelFollowupLink, 0, len(authorizedLinks))
	for _, link := range authorizedLinks {
		if link.Kind == "tracking" {
			continue
		}
		links = append(links, modelFollowupLink{link.Kind, link.ID, link.ConversationID})
	}
	return map[string]any{"id": row.ID, "revision": row.Revision, "title": row.Title,
		"summary": row.Summary, "content": row.Content, "next_action": row.NextAction, "status": row.Status,
		"links": links}
}

type followupTurnSession struct {
	core            *Core
	profile         string
	id              int64
	turnID          string
	browserOnly     bool
	items           []muxai.Item
	summaryIDs      []int64
	modelRevision   int64
	modelLinks      []store.InboxFollowupLink
	historyRevision int64
	historyLinks    map[string][]store.InboxFollowupLink
}

const matterPublicBrowserOperation = "public-browser:"

func (s *followupTurnSession) checkAccess(ctx context.Context) error {
	if !s.core.muxFollowupContextAllowed() {
		return errMuxFollowupReadPolicy
	}
	_, err := s.core.getScopedFollowup(ctx, s.profile, s.id)
	return err
}

func (s *followupTurnSession) Items(ctx context.Context) ([]muxai.Item, error) {
	if s.turnID == "" || s.browserOnly {
		return append([]muxai.Item(nil), s.items...), nil
	}
	prior, err := s.matterPriorItems(ctx)
	if err != nil {
		return nil, err
	}
	return append(prior, s.items...), nil
}

func (s *followupTurnSession) Append(ctx context.Context, item muxai.Item) error {
	var outcome struct {
		Status string `json:"status"`
	}
	if item.Kind == muxai.KindToolResult && item.IsError {
		_ = json.Unmarshal(item.Result, &outcome)
	}
	outsideReview := outcome.Status == string(toolbroker.ErrReviewOutsideMatter)
	if item.Tool == muxai.NotifyMatterTool && !outsideReview && (item.Kind == muxai.KindToolCall || item.Kind == muxai.KindToolResult) {
		s.items = append(s.items, item)
		return nil
	}
	entry := store.InboxFollowupEntry{Kind: string(item.Kind), Operation: s.turnID + ":" + item.ID}
	if s.browserOnly {
		entry.Operation = matterPublicBrowserOperation + entry.Operation
	}
	if item.TS == 0 {
		item.TS = s.core.now().UnixMilli()
	}
	entry.TS = item.TS
	switch item.Kind {
	case muxai.KindUser:
		entry.Text = item.Text
	case muxai.KindCompaction:
		return s.appendMatterCompaction(ctx, entry, item)
	case muxai.KindAssistant:
		entry.Text = item.Text
		entry.Revision, entry.Links = s.modelRevision, s.modelLinks
	case muxai.KindToolCall:
		entry.Kind, entry.Text, entry.Reason = "tool", item.Tool, item.Reason
		entry.Revision, entry.Links = s.modelRevision, s.modelLinks
	case muxai.KindToolResult:
		entry.Kind, entry.Text, entry.Status = "outcome", item.Tool+": completed", "completed"
		if outsideReview {
			entry.Text, entry.Status = toolbroker.MatterReviewElsewhereMessage, outcome.Status
			break
		}
		if item.Tool == "mux.calendar_create" && !item.IsError && !item.Synthetic && item.CalendarEvent != nil && item.CalendarEvent.ProfileID == s.profile {
			receipt, err := json.Marshal(item.CalendarEvent)
			if err != nil {
				return err
			}
			entry.Text, entry.Status, entry.Result = "Event created", "calendar_event_created", string(receipt)
		} else if item.Tool == "mux.calendar_create" || item.Tool == "mux.calendar_create_local" {
			var outcome struct {
				Data struct {
					Status string `json:"status"`
				} `json:"data"`
			}
			if json.Unmarshal(item.Result, &outcome) == nil && outcome.Data.Status == "unknown" {
				entry.Text, entry.Status = "Calendar did not confirm the outcome. Check Calendar before trying again.", "unknown"
			}
		}
		if item.IsError {
			status := "failed"
			if item.Synthetic {
				switch outcome.Status {
				case "declined", "expired", "cancelled", "stale_review", "not_permitted", "unrequested":
					status = outcome.Status
				}
			}
			entry.Status = status
			entry.Text = item.Tool + ": " + strings.ReplaceAll(status, "_", " ")
		}
	default:
		s.items = append(s.items, item)
		return nil
	}
	if err := s.appendEntry(ctx, entry); err != nil {
		return err
	}
	s.items = append(s.items, item)
	return nil
}

func (s *followupTurnSession) appendEntry(ctx context.Context, entry store.InboxFollowupEntry) error {
	current, err := s.core.getScopedFollowup(ctx, s.profile, s.id)
	if err != nil {
		return err
	}
	if entry.Revision == 0 {
		entry.Revision = current.Revision
	}
	if entry.TS == 0 {
		entry.TS = s.core.now().UnixMilli()
	}
	if _, err := s.core.Store.AppendInboxFollowupTimeline(ctx, s.profile, s.id, entry); err != nil {
		return err
	}
	s.core.publishFollowupChanged(s.profile, s.id, entry.Revision)
	return nil
}

func (s *followupTurnSession) stage(state, label string) {
	s.core.publish(map[string]any{"type": "followups.turn.stage", "profile_id": s.profile,
		"id": s.id, "turn_id": s.turnID, "state": state, "label": label})
}

func (c *Core) handleFollowupTurn(ctx context.Context, raw json.RawMessage) (any, error) {
	var p struct {
		Profile string `json:"profile_id"`
		ID      int64  `json:"id"`
		Text    string `json:"text"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.Profile == "" || p.ID < 1 || strings.TrimSpace(p.Text) == "" || len(p.Text) > 16000 {
		return nil, errors.New("select a Follow-up and enter a message of at most 16,000 bytes")
	}
	if !c.muxFollowupContextAllowed() {
		return nil, errMuxFollowupReadPolicy
	}
	row, err := c.getScopedFollowup(ctx, p.Profile, p.ID)
	if err != nil {
		return nil, err
	}
	if len(row.Links)+len(row.Sources) > store.InboxFollowupEntryLinkLimit {
		return nil, errors.New("This Follow-up has too many sources to retain a scoped chat reply.")
	}
	session := &followupTurnSession{core: c, profile: p.Profile, id: p.ID}
	turnID, _, err := c.startMuxAI(session, p.Profile, p.Text)
	if err != nil {
		return nil, err
	}
	return map[string]string{"turn_id": turnID}, nil
}

func (c *Core) finishFollowupTurn(run *muxAIRun, turn *muxai.Turn, target *followupTurnSession, bp toolbroker.Principal, result muxai.Result) {
	c.endMuxAISession(turn.Principal.TurnID, bp)
	label := ""
	if result.Status == muxai.StatusAwaiting {
		// Normal broker calls cannot reach this state. Cancel a pending result
		// from any other registry before it can become an actionable approval.
		label = toolbroker.MatterReviewElsewhereMessage
		_ = muxai.CloseOpenCalls(c.ctx, target, string(toolbroker.ErrReviewOutsideMatter), label)
		result.Status = muxai.StatusFailed
	} else if result.Status == muxai.StatusFailed || result.Status == muxai.StatusCapped {
		label = "Mux AI could not finish this Matter reply."
	}
	c.endMuxAIRun(run)
	target.stage(string(result.Status), label)
}

type followupTurnPrompt struct {
	Profile    string  `json:"profile_id"`
	ID         int64   `json:"id"`
	TurnID     string  `json:"turn_id"`
	Template   string  `json:"template,omitempty"`
	SummaryIDs []int64 `json:"summary_ids"`
}

func (s *followupTurnSession) recordPrompt() {
	state := &s.core.muxai
	state.mu.Lock()
	defer state.mu.Unlock()
	for i := range state.followupPrompts {
		if state.followupPrompts[i].TurnID == s.turnID {
			state.followupPrompts[i].SummaryIDs = s.summaryIDs
			return
		}
	}
	const retainedTurns = 32
	if len(state.followupPrompts) == retainedTurns {
		copy(state.followupPrompts, state.followupPrompts[1:])
		state.followupPrompts = state.followupPrompts[:retainedTurns-1]
	}
	template := muxAIFollowupInspection
	if s.browserOnly {
		template = muxAIMatterBrowserInstructions
	}
	state.followupPrompts = append(state.followupPrompts, followupTurnPrompt{
		Profile: s.profile, ID: s.id, TurnID: s.turnID, SummaryIDs: s.summaryIDs,
		Template: template,
	})
}

func (c *Core) inspectFollowupTurnPrompt(ctx context.Context, raw json.RawMessage) (any, error) {
	var p followupTurnPrompt
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	unavailable := map[string]bool{"available": false}
	if p.ID <= 0 || p.Profile == "" || p.TurnID == "" {
		return unavailable, nil
	}
	var found followupTurnPrompt
	c.muxai.mu.Lock()
	for _, prompt := range c.muxai.followupPrompts {
		if p.TurnID == prompt.TurnID && p.Profile == prompt.Profile && p.ID == prompt.ID {
			found = prompt
			break
		}
	}
	c.muxai.mu.Unlock()
	if found.TurnID == "" || !c.muxFollowupContextAllowed() {
		return unavailable, nil
	}
	if _, err := c.getScopedFollowup(ctx, p.Profile, p.ID); err != nil {
		return unavailable, nil
	}
	for _, id := range found.SummaryIDs {
		if _, err := c.getScopedFollowup(ctx, p.Profile, id); err != nil {
			return unavailable, nil
		}
	}
	if err := c.checkCompareProfile(ctx, p.Profile); err != nil {
		return unavailable, nil
	}
	return map[string]any{"available": true, "template": found.Template, "summary_ids": found.SummaryIDs}, nil
}
