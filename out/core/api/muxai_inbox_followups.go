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

var errMuxFollowupReadPolicy = errors.New("Allow Mux AI to read Follow-ups in its permissions before starting this chat.")

var muxAIInteractiveInstructions = prompts.MustRender("muxai/interactive/request.mustache", map[string]any{"newline": "\n", "calendar_creation_guidance": true})

var muxAITargetedInstructions = prompts.MustRender("muxai/interactive/request.mustache", map[string]any{"newline": "\n", "targeted": true, "calendar_creation_guidance": true})

var muxAIFollowupInspection = prompts.MustRender("muxai/interactive/includes/followup-inspection.mustache", map[string]any{"newline": "\n", "targeted": true})

func (c *Core) bindFollowupContext(turn *muxai.Turn) {
	turn.Instructions = muxAIInteractiveInstructions
	target, targeted := turn.Session.(*followupTurnSession)
	if targeted {
		turn.Instructions = muxAITargetedInstructions
		turn.ValidateScope = func(ctx context.Context) error {
			if !c.muxFollowupContextAllowed() {
				return errMuxFollowupReadPolicy
			}
			_, err := c.getScopedFollowup(ctx, target.profile, target.id)
			return err
		}
	}
	turn.ContextItems = func(ctx context.Context) ([]muxai.Item, error) {
		profile := turn.Principal.Profile
		if !c.muxFollowupContextAllowed() {
			if targeted {
				return nil, errMuxFollowupReadPolicy
			}
			return nil, nil
		}
		if err := c.checkCompareProfile(ctx, profile); err != nil && !targeted {
			return nil, nil
		}
		index, err := c.followupCandidates(ctx, profile)
		if err != nil {
			return nil, err
		}
		if len(index) > 24 {
			index = index[:24]
		}
		if index == nil {
			index = []store.InboxFollowupCandidate{}
		}
		data, err := json.Marshal(index)
		if err != nil {
			return nil, err
		}
		indexText, err := prompts.Render("muxai/interactive/includes/followup-active-index.mustache", map[string]any{"json": string(data)})
		if err != nil {
			return nil, err
		}
		items := []muxai.Item{{ID: turn.Principal.TurnID + "_index", Kind: muxai.KindUser, Trust: muxai.TrustQuotedData, Text: indexText}}
		if targeted {
			target.summaryIDs = make([]int64, 0, len(index))
			for _, row := range index {
				target.summaryIDs = append(target.summaryIDs, row.ID)
			}
			detail, err := c.getScopedFollowup(ctx, profile, target.id)
			if err != nil {
				return nil, err
			}
			links, err := c.followupContextLinks(ctx, profile, detail)
			if err != nil {
				return nil, err
			}
			if len(links) > store.InboxFollowupEntryLinkLimit {
				return nil, errors.New("This Follow-up has too many sources to retain a scoped chat reply.")
			}
			target.modelRevision, target.modelLinks = detail.Revision, links
			data, err := json.Marshal(modelFollowup(detail, links))
			if err != nil {
				return nil, err
			}
			detailText, err := prompts.Render("muxai/interactive/includes/followup-selected-detail.mustache", map[string]any{"json": string(data)})
			if err != nil {
				return nil, err
			}
			items = append(items, muxai.Item{ID: turn.Principal.TurnID + "_target", Kind: muxai.KindUser, Trust: muxai.TrustQuotedData, Text: detailText})
		}
		return items, nil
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

func (c *Core) followupContextLinks(ctx context.Context, profile string, row store.InboxFollowup) ([]store.InboxFollowupLink, error) {
	links := append([]store.InboxFollowupLink(nil), row.Links...)
	if len(row.Sources) == 0 {
		return links, nil
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return nil, err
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
	core          *Core
	profile       string
	id            int64
	turnID        string
	items         []muxai.Item
	summaryIDs    []int64
	modelRevision int64
	modelLinks    []store.InboxFollowupLink
}

func (s *followupTurnSession) Items(context.Context) ([]muxai.Item, error) {
	return append([]muxai.Item(nil), s.items...), nil
}

func (s *followupTurnSession) Append(ctx context.Context, item muxai.Item) error {
	entry := store.InboxFollowupEntry{Kind: string(item.Kind), Operation: s.turnID + ":" + item.ID}
	switch item.Kind {
	case muxai.KindUser:
		entry.Text = item.Text
	case muxai.KindAssistant:
		entry.Text = item.Text
		entry.Revision, entry.Links = s.modelRevision, s.modelLinks
	case muxai.KindToolCall:
		entry.Kind, entry.Text, entry.Reason = "tool", item.Tool, item.Reason
		entry.Revision, entry.Links = s.modelRevision, s.modelLinks
	case muxai.KindToolResult:
		entry.Kind, entry.Text, entry.Status = "outcome", item.Tool+": completed", "completed"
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
				var outcome struct {
					Status string `json:"status"`
				}
				if json.Unmarshal(item.Result, &outcome) == nil {
					switch outcome.Status {
					case "declined", "expired", "cancelled", "stale_review", "not_permitted", "unrequested":
						status = outcome.Status
					}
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
	entry.TS = s.core.now().UnixMilli()
	if _, err := s.core.Store.AppendInboxFollowupTimeline(ctx, s.profile, s.id, entry); err != nil {
		return err
	}
	s.core.publishFollowupChanged(s.profile, s.id, entry.Revision)
	return nil
}

func (s *followupTurnSession) stage(state, label string, approval *muxai.Approval) {
	event := map[string]any{"type": "followups.turn.stage", "profile_id": s.profile,
		"id": s.id, "turn_id": s.turnID, "state": state, "label": label}
	if approval != nil {
		event["approval_id"], event["approval"] = approval.ID, approval
	}
	s.core.publish(event)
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
	if result.Status == muxai.StatusAwaiting {
		a := result.Pending
		err := target.appendEntry(c.ctx, store.InboxFollowupEntry{
			Kind: "outcome", Operation: target.turnID + ":" + a.ID, Text: "Approval requested", Status: "pending", ApprovalID: a.ID,
		})
		if err == nil {
			c.muxai.mu.Lock()
			if c.muxai.pending == nil {
				c.muxai.pending = map[string]*muxAIPending{}
			}
			c.muxai.pending[a.ID] = &muxAIPending{turn: turn, approval: *a, brokerP: bp}
			c.muxai.mu.Unlock()
			c.endMuxAIRun(run)
			if _, err := c.getScopedFollowup(c.ctx, target.profile, target.id); err != nil {
				c.muxai.mu.Lock()
				delete(c.muxai.pending, a.ID)
				c.muxai.mu.Unlock()
				c.endMuxAISession(turn.Principal.TurnID, bp)
				return
			}
			if !a.Device {
				target.stage(muxai.StateApproval, muxai.StatusLabel(muxai.StateApproval, "", ""), a)
			} else {
				target.stage(muxai.StateApproval, muxai.StatusLabel(muxai.StateApproval, "", ""), nil)
			}
			return
		}
		result.Status = muxai.StatusFailed
	}
	c.endMuxAISession(turn.Principal.TurnID, bp)
	c.endMuxAIRun(run)
	label := ""
	if result.Status == muxai.StatusFailed || result.Status == muxai.StatusCapped {
		label = "Mux AI could not finish this Follow-up reply."
	}
	target.stage(string(result.Status), label, nil)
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
	state.followupPrompts = append(state.followupPrompts, followupTurnPrompt{
		Profile: s.profile, ID: s.id, TurnID: s.turnID, SummaryIDs: s.summaryIDs,
		Template: muxAIFollowupInspection,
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
