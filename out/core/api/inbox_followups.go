package api

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"most/core/followupsync"
	"most/core/store"
	tb "most/core/toolbroker"
)

type inboxFollowupParams struct {
	Profile          string                      `json:"profile_id"`
	ID               int64                       `json:"id"`
	Revision         int64                       `json:"revision"`
	TitleEdit        *string                     `json:"title"`
	Text             string                      `json:"text"`
	ConversationID   int64                       `json:"conversation_id"`
	ItemID           int64                       `json:"item_id"`
	Bucket           string                      `json:"bucket"`
	Query            string                      `json:"query"`
	AccountID        string                      `json:"account_id"`
	Network          string                      `json:"network"`
	UnreadOnly       bool                        `json:"unread_only"`
	Limit            int                         `json:"limit"`
	BeforeTS         int64                       `json:"before_ts"`
	BeforeID         int64                       `json:"before_id"`
	BeforeSequence   int64                       `json:"before_sequence"`
	IDs              []int64                     `json:"ids"`
	FromTS           int64                       `json:"from_ts"`
	ToTS             int64                       `json:"to_ts"`
	ExpectedRevision int64                       `json:"expected_revision"`
	ThroughRevision  int64                       `json:"through_revision"`
	Content          *string                     `json:"content"`
	Summary          *string                     `json:"summary"`
	NextAction       *string                     `json:"next_action"`
	Status           string                      `json:"status"`
	Avatar           *store.InboxFollowupAvatar  `json:"avatar"`
	Link             *store.InboxFollowupLink    `json:"link"`
	Remove           bool                        `json:"remove"`
	TriggerID        int64                       `json:"trigger_id"`
	Trigger          *store.InboxFollowupTrigger `json:"trigger"`
	SyncConflictID   string                      `json:"sync_conflict_id"`
	SyncChoice       *followupsync.Value         `json:"sync_choice"`
}

type inboxFollowupEvidence struct {
	ConversationID int64  `json:"conversation_id"`
	ItemID         int64  `json:"item_id"`
	Title          string `json:"title"`
	AccountID      string `json:"account_id"`
	Network        string `json:"network"`
	TS             int64  `json:"ts"`
	Link           string `json:"link,omitempty"`
	kind           string
	chatNativeID   string
	itemNativeID   string
}

type inboxFollowupView struct {
	store.InboxFollowup
	Unread              bool                         `json:"unread"`
	Evidence            []inboxFollowupEvidence      `json:"evidence"`
	History             []store.InboxFollowupHistory `json:"history"`
	ReadThroughRevision int64                        `json:"read_through_revision"`
	Timeline            []inboxFollowupEntryView     `json:"timeline,omitempty"`
	TimelineHasMore     bool                         `json:"timeline_has_more,omitempty"`
	LatestEntry         *inboxFollowupEntryView      `json:"latest_entry,omitempty"`
	Links               []inboxFollowupLinkView      `json:"links,omitempty"`
	Avatar              *inboxFollowupAvatarView     `json:"avatar,omitempty"`
	SyncConflicts       []inboxFollowupSyncConflict  `json:"sync_conflicts,omitempty"`
}

type inboxFollowupSyncConflict struct {
	ID       string               `json:"id"`
	Field    followupsync.Field   `json:"field"`
	Variants []followupsync.Value `json:"variants"`
	Proposal string               `json:"proposal,omitempty"`
}

type inboxFollowupCommand struct {
	Followup      inboxFollowupView `json:"followup"`
	Clarification string            `json:"clarification,omitempty"`
}

var errInboxFollowupSource = errors.New("follow-up source is unavailable")

func (c *Core) followupConversationAllowed(cv *store.Conversation, members *store.Membership, profile string) bool {
	if cv == nil || cv.ArchiveReadOnly || cv.Request || !members.In(cv, profile) || c.receiptPolicy().Incognito {
		return false
	}
	domain := chatDomain(cv)
	if domain != tb.ScopeChats && domain != tb.ScopeEmail {
		return false
	}
	policy, _ := c.chatPrivacy(cv)
	return !policy.Incognito
}

func (c *Core) followupEvidence(ctx context.Context, members *store.Membership, profile string, source store.InboxFollowupSource, strict bool) (inboxFollowupEvidence, error) {
	var view inboxFollowupEvidence
	cv, err := c.reads.GetConversation(ctx, source.ConversationID)
	if err != nil {
		return view, err
	}
	if cv != nil && cv.Kind == store.ConversationKindEvent && source.ItemID != 0 {
		it, err := c.reads.AnalyzerUnredactedItem(ctx, source.ItemID)
		if err != nil {
			return view, err
		}
		allowed, err := analyzerSourceAllowed(ctx, c.reads, members, profile, cv)
		if err != nil {
			return view, err
		}
		if !allowed || c.receiptPolicy().Incognito || !muxAILinkItemMatches(cv, it, "event") ||
			(source.AccountID != "" && (cv.AccountID != source.AccountID || cv.NativeID != source.ChatNativeID || it.NativeID != source.ItemNativeID)) {
			return view, errInboxFollowupSource
		}
		payload, _ := eventPayload(it)
		view = inboxFollowupEvidence{ConversationID: cv.ID, ItemID: it.ID, Title: payload.Title,
			AccountID: cv.AccountID, Network: cv.Network, TS: it.TS,
			kind: "event", chatNativeID: cv.NativeID, itemNativeID: it.NativeID}
		if !strict {
			if key := c.muxAILinkKey(ctx, true); key != nil {
				view.Link = (muxAILink{Profile: profile, Account: cv.AccountID, Chat: cv.ID, Kind: "event",
					Target: it.ID, FollowupSource: followupSourceFingerprint(cv.NativeID, it.NativeID)}).url(key)
			}
		}
		return view, nil
	}
	if !c.followupConversationAllowed(cv, members, profile) || (source.AccountID != "" && (cv.AccountID != source.AccountID || cv.NativeID != source.ChatNativeID)) {
		return view, errInboxFollowupSource
	}
	account, err := c.reads.GetAccount(ctx, cv.AccountID)
	if err != nil {
		return view, err
	}
	if account == nil || account.Network != cv.Network {
		return view, errInboxFollowupSource
	}
	view = inboxFollowupEvidence{ConversationID: cv.ID, ItemID: source.ItemID, Title: cv.Title, AccountID: cv.AccountID, Network: cv.Network, TS: cv.LastActivityTS, chatNativeID: cv.NativeID}
	kind := "chat"
	if source.ItemID != 0 {
		it, err := c.reads.AnalyzerUnredactedItem(ctx, source.ItemID)
		if err != nil {
			return inboxFollowupEvidence{}, err
		}
		if it == nil || (it.Kind != "message" && it.Kind != "email") || !muxAILinkItemMatches(cv, it, it.Kind) || (source.AccountID != "" && it.NativeID != source.ItemNativeID) {
			if strict {
				return inboxFollowupEvidence{}, errInboxFollowupSource
			}
			// Keep an authorized chat title so the user can detach the missing item.
			view.TS = 0
			return view, nil
		}
		kind, view.TS, view.itemNativeID = it.Kind, it.TS, it.NativeID
	}
	view.kind = kind
	if !strict {
		if key := c.muxAILinkKey(ctx, true); key != nil {
			view.Link = (muxAILink{Profile: profile, Account: cv.AccountID, Chat: cv.ID, Kind: kind,
				Target: source.ItemID, FollowupSource: followupSourceFingerprint(view.chatNativeID, view.itemNativeID)}).url(key)
		}
	}
	return view, nil
}

func (c *Core) followupView(ctx context.Context, members *store.Membership, profile string, f store.InboxFollowup, detail bool) (inboxFollowupView, error) {
	view := inboxFollowupView{InboxFollowup: f, Evidence: []inboxFollowupEvidence{}, History: []store.InboxFollowupHistory{}}
	for _, src := range f.Sources {
		ev, err := c.followupEvidence(ctx, members, profile, src, false)
		if errors.Is(err, errInboxFollowupSource) {
			continue
		}
		if err != nil {
			return view, err
		}
		view.Evidence = append(view.Evidence, ev)
		if detail && ev.kind != "" {
			linkedID := ev.ItemID
			if ev.kind == "chat" {
				linkedID = ev.ConversationID
			}
			view.Links = append(view.Links, inboxFollowupLinkView{Kind: ev.kind, ID: linkedID,
				ConversationID: ev.ConversationID, Title: ev.Title, Link: ev.Link})
		}
	}
	if err := c.projectFollowupTimeline(ctx, members, profile, &view, detail); err != nil {
		return view, err
	}
	if !detail {
		view.Content, view.NextAction = "", ""
	}
	if detail {
		for _, ref := range f.Links {
			if ref.Anchor == "" {
				continue
			}
			resolved, v, err := c.resolveFollowupLink(ctx, members, profile, ref)
			if errors.Is(err, errInboxFollowupSource) {
				if ref.Kind == "tracking" && !c.receiptPolicy().Incognito {
					view.Links = append(view.Links, inboxFollowupLinkView{Kind: ref.Kind, ID: ref.ID})
				}
				continue
			}
			if err != nil {
				return view, err
			}
			if v.Link == "" {
				if key := c.muxAILinkKey(ctx, true); key != nil {
					v.Link = typedFollowupToken(profile, resolved).url(key)
				}
			}
			if detail && !slices.ContainsFunc(view.Links, func(old inboxFollowupLinkView) bool {
				if v.Kind == "tracking" && old.Kind == v.Kind {
					return old.ConversationID == v.ConversationID
				}
				return old.Kind == v.Kind && old.ID == v.ID && old.ConversationID == v.ConversationID
			}) {
				view.Links = append(view.Links, v)
			}
		}
	}
	var avatarErr error
	view.Avatar, avatarErr = c.followupAvatarView(ctx, members, profile, f.Avatar)
	if avatarErr != nil {
		return view, avatarErr
	}

	if detail {
		var err error
		view.History, err = c.reads.InboxFollowupHistory(ctx, profile, f.ID, f.Revision)
		if err != nil {
			return view, err
		}
		if !c.receiptPolicy().Incognito {
			conflicts, err := c.reads.FollowupSyncConflicts(ctx, profile, f.ID)
			if err != nil {
				return view, err
			}
			modelProposalUsable := f.ClosedTS == 0 && !slices.ContainsFunc(conflicts, func(conflict followupsync.Conflict) bool {
				return conflict.Field == followupsync.Lifecycle
			})
			for _, conflict := range conflicts {
				row := inboxFollowupSyncConflict{ID: conflict.ID, Field: conflict.Field}
				for _, variant := range conflict.Variants {
					if !slices.Contains(row.Variants, variant.Value) {
						row.Variants = append(row.Variants, variant.Value)
					}
				}
				if modelProposalUsable && conflict.Field.IsText() {
					review, err := c.reads.FollowupSyncReview(ctx, f.ID, conflict.ID)
					if err != nil {
						return view, err
					}
					if review.Outcome == followupsync.ReviewProposed && review.Field == conflict.Field {
						row.Proposal = review.Text
					}
				}
				view.SyncConflicts = append(view.SyncConflicts, row)
			}
		}
	}
	return view, nil
}

func (c *Core) listInboxFollowups(ctx context.Context, members *store.Membership, profile string, p inboxFollowupParams) ([]inboxFollowupView, error) {
	list := make([]inboxFollowupView, 0)
	if (p.Bucket != "" && p.Bucket != "active" && p.Bucket != "past") ||
		(p.BeforeID == 0) != (p.BeforeTS == 0) || p.BeforeID < 0 || p.BeforeTS < 0 || utf8.RuneCountInString(p.Query) > 256 || p.FromTS < 0 || p.ToTS < 0 || p.ToTS > 0 && p.FromTS >= p.ToTS {
		return nil, errors.New("invalid follow-up list options")
	}
	limit := p.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 100)
	past := p.Bucket == "past"
	for {
		rows, err := c.reads.SearchInboxFollowups(ctx, profile, past, p.UnreadOnly, strings.ToLower(strings.TrimSpace(p.Query)), p.BeforeTS, p.BeforeID, p.FromTS, p.ToTS, limit)
		if err != nil {
			return nil, err
		}
		for _, f := range rows {
			p.BeforeID, p.BeforeTS = f.ID, f.ActivityTS
			if past {
				p.BeforeTS = f.ClosedTS
			}
			view, err := c.followupView(ctx, members, profile, f, false)
			if err != nil {
				return nil, err
			}
			if p.AccountID != "" || p.Network != "" {
				if !slices.ContainsFunc(view.Evidence, func(e inboxFollowupEvidence) bool {
					return (p.AccountID == "" || p.AccountID == e.AccountID) && (p.Network == "" || p.Network == e.Network)
				}) {
					continue
				}
			}
			list = append(list, view)
			if len(list) == limit {
				return list, nil
			}
		}
		if len(rows) < limit {
			return list, nil
		}
	}
}

func (c *Core) handleInboxFollowups(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	p, err := parse[inboxFollowupParams](raw)
	if err != nil {
		return nil, err
	}
	prefs, err := c.reads.Prefs(ctx, "")
	if err != nil {
		return nil, err
	}
	profile := prefs["profile.active"]
	if profile == "" {
		profile = store.GlobalProfile
	}
	if p.Profile != "" && p.Profile != profile {
		return nil, store.ErrInboxFollowupProfile
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return nil, err
	}
	if profile != store.EverythingProfile && members.Profile(profile) == nil {
		return nil, store.ErrInboxFollowupProfile
	}

	var result any
	switch method {
	case "followups.list":
		result, err = c.listInboxFollowups(ctx, members, profile, p)
	case "followups.linked":
		result, err = c.linkedInboxFollowups(ctx, members, profile)
	case "followups.get_many":
		result, err = c.nativeFollowupMany(ctx, members, profile, p.IDs)
	case "followups.tracking_candidates":
		result, err = c.followupTrackingCandidates(ctx, members, profile, p.Query, p.Limit)
	case "followups.mark_read":
		err = c.Store.MarkInboxFollowupRead(ctx, profile, p.ID, p.ThroughRevision)
		if err == nil {
			c.publishFollowupChanged(profile, p.ID, 0)
			result = map[string]any{"through_revision": p.ThroughRevision}
		}
	case "followups.triggers", "followups.set_trigger", "followups.remove_trigger":
		result, err = c.handleFollowupTriggers(ctx, profile, method, p)
	case "followups.get":
		f, loadErr := c.reads.InboxFollowup(ctx, profile, p.ID)
		if loadErr != nil {
			return nil, loadErr
		}
		result, err = c.followupView(ctx, members, profile, f, true)
	case "followups.timeline":
		result, err = c.followupTimelinePage(ctx, members, profile, p.ID, p.BeforeSequence)
	case "followups.resolve_sync_conflict":
		if profile != store.GlobalProfile || c.receiptPolicy().Incognito || p.ID <= 0 || p.SyncChoice == nil {
			return nil, store.ErrFollowupSyncConflictChanged
		}
		f, resolveErr := c.Store.ResolveFollowupSyncConflict(ctx, p.ID, p.SyncConflictID, *p.SyncChoice, c.now().UnixMilli())
		if resolveErr != nil {
			return nil, resolveErr
		}
		c.publishFollowupChanged(profile, f.ID, f.Revision)
		result, err = c.followupView(ctx, members, profile, f, true)
	default:
		result, err = c.mutateInboxFollowup(ctx, members, profile, method, p)
	}
	if err != nil {
		return nil, err
	}
	if err := c.checkCompareProfile(ctx, profile); err != nil {
		return nil, err
	}
	return result, nil
}

func (c *Core) mutateInboxFollowup(ctx context.Context, members *store.Membership, profile, method string, p inboxFollowupParams) (any, error) {
	now := c.now().In(c.location())
	var f store.InboxFollowup
	var label, clarification string
	if method == "followups.create" {
		if p.TitleEdit == nil {
			return nil, errors.New("enter a follow-up title")
		}
		f.Status, label = "open", "Created follow-up"
		if err := c.applyFollowupFields(ctx, members, profile, &f, p, now.UnixMilli()); err != nil {
			return nil, err
		}

		if p.ConversationID != 0 || p.ItemID != 0 {
			src, err := c.requireInboxFollowupSource(ctx, members, profile, p)
			if err != nil {
				return nil, err
			}
			f.Sources = []store.InboxFollowupSource{src}
		}
	} else {
		var err error
		f, err = c.reads.InboxFollowup(ctx, profile, p.ID)
		if err != nil {
			return nil, err
		}
		expected := p.Revision
		if method == "followups.update" || method == "followups.attach" {
			expected = p.ExpectedRevision
		}
		if f.Revision != expected {
			return nil, store.ErrInboxFollowupRevision
		}
		if method == "followups.update" {
			if err := c.applyFollowupFields(ctx, members, profile, &f, p, now.UnixMilli()); err != nil {
				return nil, err
			}
			label = "Updated follow-up"
		} else if method == "followups.attach" {
			previousLinks := slices.Clone(f.Links)
			if err := c.mutateFollowupLink(ctx, members, profile, &f, p); err != nil {
				return nil, err
			}
			label = "Attached source"
			if p.Remove {
				label = "Detached source"
			}
			if p.Link.Kind == "tracking" && slices.Equal(previousLinks, f.Links) {
				label = ""
			}
		} else if method == "followups.dismiss" {
			label = "Dismissed"
			if f.Status == "dismissed" {
				label = ""
			}
			f.Status = "dismissed"
			if label != "" {
				f.ClosedTS = now.UnixMilli()
			}
		} else {
			label, clarification, err = c.applyInboxFollowupCommand(ctx, members, profile, &f, p, now)
			if err != nil {
				return nil, err
			}
		}
	}
	if label != "" {
		var err error
		f, err = c.Store.SaveInboxFollowup(ctx, profile, f, now.UnixMilli(), label)
		if err != nil {
			return nil, err
		}
		c.publishFollowupChanged(profile, f.ID, f.Revision)
	}
	view, err := c.followupView(ctx, members, profile, f, true)
	if method == "followups.command" {
		return inboxFollowupCommand{Followup: view, Clarification: clarification}, err
	}
	return view, err
}

func (c *Core) publishFollowupChanged(profile string, id, revision int64) {
	c.publish(map[string]any{"type": "followups.changed", "profile_id": profile, "id": id, "revision": revision})
}

func (c *Core) requireInboxFollowupSource(ctx context.Context, members *store.Membership, profile string, p inboxFollowupParams) (store.InboxFollowupSource, error) {
	source := store.InboxFollowupSource{ConversationID: p.ConversationID, ItemID: p.ItemID}
	ev, err := c.followupEvidence(ctx, members, profile, source, true)
	source.AccountID, source.ChatNativeID, source.ItemNativeID = ev.AccountID, ev.chatNativeID, ev.itemNativeID
	return source, err
}

func (c *Core) applyInboxFollowupCommand(ctx context.Context, members *store.Membership, profile string, f *store.InboxFollowup, p inboxFollowupParams, now time.Time) (label, clarification string, err error) {
	text := strings.TrimSpace(p.Text)
	if utf8.RuneCountInString(text) > 1000 {
		return "", "Enter a shorter update.", nil
	}
	switch lower := strings.ToLower(text); {
	case lower == "undo":
		state, found, err := c.reads.InboxFollowupUndoState(ctx, profile, f.ID, f.Revision)
		if err != nil {
			return "", "", err
		}
		if !found {
			return "", "No change to undo.", nil
		}
		f.InboxFollowupState = state
		return "Undid last change", "", nil
	case lower == "done" || lower == "bought it yesterday":
		if lower == "bought it yesterday" {
			f.Progress = "Bought " + now.AddDate(0, 0, -1).Format("Jan 2, 2006")
		} else if f.Status == "done" {
			return "", "", nil
		}
		f.Status, f.ClosedTS = "done", now.UnixMilli()
		return "Marked done", "", nil
	case lower == "waiting" || lower == "reopen":
		status, label := "open", "Reopened"
		if lower == "waiting" {
			status, label = "waiting", "Marked waiting"
		}
		if f.Status == status {
			return "", "", nil
		}
		f.Status, f.ClosedTS = status, 0
		return label, "", nil
	case strings.HasPrefix(lower, "update:"):
		progress := strings.TrimSpace(text[len("update:"):])
		if progress == "" {
			return "", "What progress would you like to record?", nil
		}
		if f.Progress == progress {
			return "", "", nil
		}
		f.Progress = progress
		return "Updated progress", "", nil
	case lower == "clear due date":
		if f.DueTS == 0 {
			return "", "", nil
		}
		f.DueTS = 0
		return "Cleared due date", "", nil
	case strings.HasPrefix(lower, "due "):
		date, err := time.ParseInLocation(time.DateOnly, strings.TrimSpace(text[len("due "):]), now.Location())
		if err != nil || date.Year() < 1971 || date.Year() > 9999 {
			return "", "Which date? Enter due YYYY-MM-DD.", nil
		}
		if f.DueTS == date.UnixMilli() {
			return "", "", nil
		}
		f.DueTS = date.UnixMilli()
		return "Changed due date", "", nil
	case strings.HasPrefix(lower, "remind"):
		return "", "Follow-up reminders are unavailable. Enter due YYYY-MM-DD to record a deadline.", nil
	case lower == "attach" || lower == "detach":
		return c.changeInboxFollowupEvidence(ctx, members, profile, f, p, lower)
	default:
		return "", "Try done, waiting, reopen, undo, update: …, or due YYYY-MM-DD.", nil
	}
}

func (c *Core) changeInboxFollowupEvidence(ctx context.Context, members *store.Membership, profile string, f *store.InboxFollowup, p inboxFollowupParams, action string) (string, string, error) {
	if p.ConversationID <= 0 || p.ItemID < 0 {
		return "", "Choose the exact chat or message first.", nil
	}
	index := slices.IndexFunc(f.Sources, func(s store.InboxFollowupSource) bool {
		return s.ConversationID == p.ConversationID && s.ItemID == p.ItemID
	})
	if action == "detach" {
		if index < 0 {
			return "", "That source is not attached.", nil
		}
		f.Sources = slices.Delete(f.Sources, index, index+1)
		return "Detached evidence", "", nil
	}
	src, err := c.requireInboxFollowupSource(ctx, members, profile, p)
	if err != nil {
		return "", "", err
	}
	if index >= 0 {
		if f.Sources[index] == src {
			return "", "", nil
		}
		f.Sources[index] = src
	} else {
		if len(f.Sources) >= 32 {
			return "", "Detach an existing source before attaching another.", nil
		}
		f.Sources = append(f.Sources, src)
	}
	return "Attached evidence", "", nil
}
