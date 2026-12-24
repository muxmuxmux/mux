package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"most/core/muxai"
	"most/core/prompts"
	"most/core/store"
	"most/core/toolbroker"
)

type muxFollowupEdit struct {
	Profile       string              `json:"profile_id"`
	ID            int64               `json:"id"`
	Revision      int64               `json:"expected_revision"`
	Title         *string             `json:"title,omitempty"`
	Content       *string             `json:"content,omitempty"`
	Summary       *string             `json:"summary,omitempty"`
	NextAction    *string             `json:"next_action"`
	Status        *string             `json:"status,omitempty"`
	AddLinks      []modelFollowupLink `json:"add_links,omitempty"`
	resolved      []inboxFollowupLinkView
	binding       string
	currentTitle  string
	conversations []string
}

func (c *Core) muxFollowupTarget(session string) int64 {
	c.muxai.mu.Lock()
	defer c.muxai.mu.Unlock()
	return c.muxai.followupTargets[session]
}

func (c *Core) muxFollowupEdit(ctx context.Context, call *toolbroker.Call) (muxFollowupEdit, store.InboxFollowup, error) {
	var edit muxFollowupEdit
	if err := call.Decode(&edit); err != nil {
		return edit, store.InboxFollowup{}, err
	}
	if !c.muxFollowupContextAllowed() || c.AssistantApprovalPolicy().Decide(toolbroker.GroupLocal) == toolbroker.DecisionNever {
		return edit, store.InboxFollowup{}, mcpToolFailure("mux__update_followup", toolbroker.ErrDenied, "follow_up_access_is_blocked", nil)
	}
	edit.Profile = call.Profile
	if edit.ID <= 0 || edit.Revision <= 0 || edit.NextAction == nil || len(edit.AddLinks) > 8 {
		return edit, store.InboxFollowup{}, mcpToolFailure("mux__update_followup", toolbroker.ErrInvalidArgument, "provide_an_exact_id_revision", nil)
	}
	if target := c.muxFollowupTarget(call.SessionID); target != 0 && target != edit.ID {
		return edit, store.InboxFollowup{}, mcpToolFailure("mux__update_followup", toolbroker.ErrNotFound, "follow_up_is_unavailable", nil)
	}
	row, err := c.getScopedFollowup(ctx, call.Profile, edit.ID)
	if err != nil {
		return edit, row, mcpToolFailure("mux__update_followup", toolbroker.ErrNotFound, "follow_up_is_unavailable", nil)
	}
	if row.Revision != edit.Revision {
		return edit, row, mcpToolFailure("mux__update_followup", toolbroker.ErrStaleReview, "followup_revision_mismatch", nil)
	}
	p := inboxFollowupParams{TitleEdit: edit.Title, Content: edit.Content, Summary: edit.Summary, NextAction: edit.NextAction}
	if edit.Status != nil {
		p.Status = *edit.Status
		if p.Status == "" {
			return edit, row, mcpToolFailure("mux__update_followup", toolbroker.ErrInvalidArgument, "invalid_status", nil)
		}
	}
	edit.currentTitle = row.Title
	planned := row
	if err := c.applyFollowupFields(ctx, nil, call.Profile, &planned, p, c.now().UnixMilli()); err != nil {
		return edit, row, mcpToolFailure("mux__update_followup", toolbroker.ErrInvalidArgument, "field_validation", map[string]any{"message": err.Error()})
	}
	for _, field := range []struct {
		request   *string
		validated string
	}{
		{edit.Title, planned.Title}, {edit.Content, planned.Content}, {edit.Summary, planned.Summary}, {edit.NextAction, planned.NextAction},
	} {
		if field.request != nil {
			*field.request = field.validated
		}
	}
	if len(edit.AddLinks) == 0 {
		return edit, planned, nil
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return edit, row, err
	}
	bindings := make([]store.InboxFollowupLink, 0, len(edit.AddLinks))
	for _, requested := range edit.AddLinks {
		if requested.Kind == "tracking" {
			return edit, row, mcpToolFailure("mux__update_followup", toolbroker.ErrNotFound, "follow_up_link_is_unavailable", nil)
		}
		link := store.InboxFollowupLink{Kind: requested.Kind, ID: requested.ID, ConversationID: requested.ConversationID}
		anchor, view, err := c.resolveFollowupLink(ctx, members, call.Profile, link)
		if err != nil {
			return edit, row, mcpToolFailure("mux__update_followup", toolbroker.ErrNotFound, "follow_up_link_is_unavailable", nil)
		}
		if anchor.ConversationID != 0 {
			conv, err := c.reads.GetConversation(ctx, anchor.ConversationID)
			if err != nil || conv == nil || !call.AccountAllowed(conv.Network, conv.AccountID) {
				return edit, row, mcpToolFailure("mux__update_followup", toolbroker.ErrNotFound, "follow_up_link_is_unavailable", nil)
			}
			edit.conversations = append(edit.conversations, idStr(anchor.ConversationID))
		}
		if err := c.mutateFollowupLink(ctx, members, call.Profile, &planned, inboxFollowupParams{Link: &anchor}); err != nil {
			return edit, row, mcpToolFailure("mux__update_followup", toolbroker.ErrInvalidArgument, "could_not_attach_the_exact", nil)
		}
		view.Link = ""
		edit.resolved = append(edit.resolved, view)
		bindings = append(bindings, anchor)
	}
	raw, err := json.Marshal(bindings)
	if err != nil {
		return edit, row, err
	}
	digest := sha256.Sum256(raw)
	edit.binding = hex.EncodeToString(digest[:])
	return edit, planned, nil
}

func (c *Core) registerMuxAIFollowupTools() {
	b := c.muxAIBroker()
	getFollowupsPrompt := prompts.MustTool("mux__get_followups")
	get := toolbroker.Tool{Name: "mux.get_followups", Group: toolbroker.GroupRead, Interactive: true,
		Description: getFollowupsPrompt.Description,
		Input:       getFollowupsPrompt.Input,
		Run:         c.muxGetFollowups}
	searchFollowupsPrompt := prompts.MustTool("mux__search_followups")
	search := toolbroker.Tool{Name: "mux.search_followups", Group: toolbroker.GroupRead, Interactive: true,
		Description: searchFollowupsPrompt.Description,
		Input:       searchFollowupsPrompt.Input,
		Run:         c.muxSearchFollowups}
	updateFollowupPrompt := prompts.MustTool("mux__update_followup")
	update := toolbroker.Tool{Name: "mux.update_followup", Group: toolbroker.GroupLocal, Interactive: true,
		Description: updateFollowupPrompt.Description,
		Input:       updateFollowupPrompt.Input,
		Scopes:      []toolbroker.Scope{muxai.ScopeFollowupUpdate}, Approval: toolbroker.ApprovalAlways, AlwaysCard: true,
		CardReason: "Follow-up changes require your review.",
		Prepare: func(ctx context.Context, call *toolbroker.Call) (*toolbroker.Review, error) {
			edit, _, err := c.muxFollowupEdit(ctx, call)
			if err != nil {
				return nil, err
			}
			detail, err := json.Marshal(struct {
				muxFollowupEdit
				Links []inboxFollowupLinkView `json:"add_links,omitempty"`
			}{edit, edit.resolved})
			if err != nil {
				return nil, err
			}
			return &toolbroker.Review{Summary: mcpToolReview("mux__update_followup", map[string]any{"title": edit.currentTitle}), Detail: detail,
				Binding: edit.binding, Conversations: edit.conversations}, nil
		},
		Execute: func(ctx context.Context, call *toolbroker.Call, reviewed *toolbroker.Review) (*toolbroker.Result, error) {
			edit, planned, err := c.muxFollowupEdit(ctx, call)
			if err != nil {
				return nil, err
			}
			if edit.binding != reviewed.Binding || !call.Grant.ConversationsAllowed(edit.conversations) {
				return nil, mcpToolFailure("mux__update_followup", toolbroker.ErrStaleReview, "followup_links_stale", nil)
			}
			saved, err := c.Store.SaveInboxFollowup(ctx, call.Profile, planned, c.now().UnixMilli(), "Updated follow-up")
			if errors.Is(err, store.ErrInboxFollowupRevision) {
				return nil, mcpToolFailure("mux__update_followup", toolbroker.ErrStaleReview, "update_stale", nil)
			}
			if err != nil {
				return nil, err
			}
			c.publishFollowupChanged(call.Profile, saved.ID, saved.Revision)
			res := &toolbroker.Result{}
			if call.Source == toolbroker.SourceMuxAI {
				res.ReceiptSources = c.muxAIFollowupReceipt(ctx, call.Profile, saved)
			}
			err = mcpToolData(res, "mux__update_followup", "success", map[string]any{"id": saved.ID, "revision": saved.Revision})
			return res, err
		}}
	for _, tool := range []toolbroker.Tool{get, search, update} {
		b.MustRegister(toolbroker.RegistryMux, tool)
	}
	c.registerMuxAIMatterTools()
	c.registerMuxAIMatterNotification()
}

func (c *Core) muxAIFollowupReceipt(ctx context.Context, profile string, saved store.InboxFollowup) []toolbroker.Record {
	key := c.muxAILinkKey(ctx, true)
	if key == nil {
		return nil
	}
	link := muxAILink{Profile: profile, Kind: muxAIFollowupReceiptKind, Target: saved.ID, FollowupRevision: saved.Revision,
		FollowupAnchor: followupSourceFingerprint(idStr(saved.Revision), idStr(saved.ActivityTS))}
	return []toolbroker.Record{{Kind: "followup", ProfileID: profile, LocalLink: link.url(key)}}
}

func (c *Core) openMuxAIFollowupReceipt(ctx context.Context, token muxAILink) (muxAILinkDestination, error) {
	if token.Target <= 0 || token.FollowupRevision <= 0 || token.FollowupAnchor == "" || token.Account != "" || token.Chat != 0 {
		return muxAILinkDestination{}, errMuxAILinkUnavailable
	}
	f, err := c.getScopedFollowup(ctx, token.Profile, token.Target)
	if err != nil || f.Revision < token.FollowupRevision {
		return muxAILinkDestination{}, errMuxAILinkUnavailable
	}
	history, err := c.reads.InboxFollowupHistory(ctx, token.Profile, f.ID, token.FollowupRevision)
	if err != nil || len(history) == 0 || history[0].Revision != token.FollowupRevision ||
		token.FollowupAnchor != followupSourceFingerprint(idStr(history[0].Revision), idStr(history[0].TS)) ||
		c.receiptPolicy().Incognito || c.checkCompareProfile(ctx, token.Profile) != nil {
		return muxAILinkDestination{}, errMuxAILinkUnavailable
	}
	return muxAILinkDestination{FollowupID: f.ID}, nil
}

func (c *Core) muxGetFollowups(ctx context.Context, call *toolbroker.Call) (*toolbroker.Result, error) {
	if !c.muxFollowupContextAllowed() {
		return nil, mcpToolFailure("mux__get_followups", toolbroker.ErrDenied, "follow_up_access_is_blocked", nil)
	}
	var p struct {
		Profile string  `json:"profile_id"`
		IDs     []int64 `json:"ids"`
	}
	if err := call.Decode(&p); err != nil {
		return nil, err
	}
	if len(p.IDs) < 1 || len(p.IDs) > 8 {
		return nil, mcpToolFailure("mux__get_followups", toolbroker.ErrInvalidArgument, "provide_one_to_eight_exact", nil)
	}
	target := c.muxFollowupTarget(call.SessionID)
	rows := make([]map[string]any, 0, len(p.IDs))
	for _, id := range p.IDs {
		if id < 1 || (target != 0 && target != id) {
			return nil, mcpToolFailure("mux__get_followups", toolbroker.ErrNotFound, "follow_up_is_unavailable", nil)
		}
		row, err := c.getScopedFollowup(ctx, call.Profile, id)
		if err != nil {
			return nil, mcpToolFailure("mux__get_followups", toolbroker.ErrNotFound, "follow_up_is_unavailable", nil)
		}
		links, err := c.followupContextLinks(ctx, nil, call.Profile, row)
		if err != nil {
			return nil, mcpToolFailure("mux__get_followups", toolbroker.ErrNotFound, "follow_up_is_unavailable", nil)
		}
		rows = append(rows, modelFollowup(row, links))
	}
	res := &toolbroker.Result{}
	err := res.SetData(rows)
	return res, err
}

func (c *Core) muxSearchFollowups(ctx context.Context, call *toolbroker.Call) (*toolbroker.Result, error) {
	if !c.muxFollowupContextAllowed() {
		return nil, mcpToolFailure("mux__search_followups", toolbroker.ErrDenied, "follow_up_access_is_blocked", nil)
	}
	var p struct {
		Profile string `json:"profile_id"`
		Query   string `json:"query"`
		FromTS  int64  `json:"from_ts"`
		ToTS    int64  `json:"to_ts"`
	}
	if err := call.Decode(&p); err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(p.Query) > 256 || p.FromTS < 0 || p.ToTS < 0 || (p.ToTS != 0 && p.FromTS >= p.ToTS) {
		return nil, mcpToolFailure("mux__search_followups", toolbroker.ErrInvalidArgument, "invalid_follow_up_search_options", nil)
	}
	if err := c.checkCompareProfile(ctx, call.Profile); err != nil {
		return nil, err
	}
	rows := []store.InboxFollowupCandidate{}
	if !c.receiptPolicy().Incognito {
		members, err := c.reads.LoadMembership(ctx)
		if err != nil {
			return nil, err
		}
		target := c.muxFollowupTarget(call.SessionID)
		result, err := c.reads.SearchInboxFollowups(ctx, call.Profile, false, false,
			strings.ToLower(strings.TrimSpace(p.Query)), 0, 0, p.FromTS, p.ToTS, 100)
		if err != nil {
			return nil, err
		}
		for _, row := range result {
			if target != 0 && row.ID != target {
				continue
			}
			visible, err := c.followupModelVisible(ctx, members, call.Profile, row)
			if err != nil {
				return nil, err
			}
			if visible {
				rows = append(rows, store.InboxFollowupCandidate{ID: row.ID, Title: row.Title, Summary: row.Summary})
			}
			if len(rows) == 20 {
				break
			}
		}
	}
	if err := c.checkCompareProfile(ctx, call.Profile); err != nil {
		return nil, err
	}
	res := &toolbroker.Result{}
	err := res.SetData(rows)
	return res, err
}
