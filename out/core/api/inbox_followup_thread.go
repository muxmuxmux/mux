package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"maunium.net/go/mautrix/id"
	"slices"
	"strings"
	"unicode/utf8"

	"most/core/store"
)

type inboxFollowupLinkView struct {
	Kind           string `json:"kind"`
	ID             int64  `json:"id"`
	ConversationID int64  `json:"conversation_id,omitempty"`
	Title          string `json:"title,omitempty"`
	Link           string `json:"link,omitempty"`
}

type inboxFollowupAvatarView struct {
	store.InboxFollowupAvatar
	Title      string `json:"title,omitempty"`
	EventType  string `json:"event_type,omitempty"`
	AllDay     bool   `json:"all_day,omitempty"`
	PictureURI string `json:"picture_uri,omitempty"`
}

type inboxFollowupEntryView struct {
	Title string `json:"title,omitempty"`
	store.InboxFollowupEntry
	Links    []inboxFollowupLinkView    `json:"links,omitempty"`
	Creation *inboxFollowupCreationView `json:"creation,omitempty"`
}

type inboxFollowupCreationView struct {
	Content    string `json:"content,omitempty"`
	Summary    string `json:"summary,omitempty"`
	NextAction string `json:"next_action,omitempty"`
}

func (c *Core) followupCalendarOccurrence(ctx context.Context, profile string, eventID int64) (string, int64, error) {
	it, err := c.reads.AnalyzerUnredactedItem(ctx, eventID)
	if err != nil {
		return "", 0, err
	}
	if it == nil {
		return "", 0, errInboxFollowupSource
	}
	cv, err := c.reads.GetConversation(ctx, it.ConversationID)
	if err != nil {
		return "", 0, err
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return "", 0, err
	}
	if cv == nil || cv.NativeID == "" || it.NativeID == "" || cv.ArchiveReadOnly || cv.Request || !members.In(cv, profile) || !muxAILinkItemMatches(cv, it, "event") {
		return "", 0, errInboxFollowupSource
	}
	if policy, _ := c.chatPrivacy(cv); policy.Incognito {
		return "", 0, errInboxFollowupSource
	}
	account, err := c.reads.GetAccount(ctx, cv.AccountID)
	if err != nil {
		return "", 0, err
	}
	payload, ok := eventPayload(it)
	if account == nil || account.Network != cv.Network || !ok || payload.Cancelled || payload.Start <= 0 || payload.EventID == "" || payload.CalendarID == "" {
		return "", 0, errInboxFollowupSource
	}
	anchor, _ := json.Marshal([]any{cv.AccountID, cv.NativeID, it.NativeID, payload.CalendarID, payload.EventID, payload.Start})
	return followupSourceFingerprint("calendar occurrence", string(anchor)), payload.Start, nil
}

func (c *Core) resolveFollowupLink(ctx context.Context, members *store.Membership, profile string, link store.InboxFollowupLink) (store.InboxFollowupLink, inboxFollowupLinkView, error) {
	view := inboxFollowupLinkView{Kind: link.Kind, ID: link.ID, ConversationID: link.ConversationID}
	if link.ID <= 0 || c.receiptPolicy().Incognito {
		return link, view, errInboxFollowupSource
	}
	var anchor string
	switch link.Kind {
	case "chat", "message", "email":
		src := store.InboxFollowupSource{ConversationID: link.ConversationID}
		if link.Kind == "chat" {
			if link.ConversationID != 0 && link.ConversationID != link.ID {
				return link, view, errInboxFollowupSource
			}
			src.ConversationID = link.ID
		} else {
			src.ItemID = link.ID
		}
		e, err := c.followupEvidence(ctx, members, profile, src, true)
		if err != nil {
			return link, view, err
		}
		if link.Kind == "message" && e.kind != "message" || link.Kind == "email" && e.kind != "email" {
			return link, view, errInboxFollowupSource
		}
		anchor = followupSourceFingerprint(e.AccountID+":"+e.chatNativeID, e.itemNativeID)
		view.ConversationID, link.ConversationID, view.Title = e.ConversationID, e.ConversationID, e.Title

	case "event":
		var err error
		anchor, _, err = c.followupCalendarOccurrence(ctx, profile, link.ID)
		if err != nil {
			return link, view, err
		}
		it, err := c.reads.GetItem(ctx, link.ID)
		if err != nil {
			return link, view, err
		}
		if it == nil || link.ConversationID != 0 && link.ConversationID != it.ConversationID {
			return link, view, errInboxFollowupSource
		}
		payload, ok := eventPayload(it)
		if !ok {
			return link, view, errInboxFollowupSource
		}
		view.Title, view.ConversationID, link.ConversationID = payload.Title, it.ConversationID, it.ConversationID
	case "person":
		if link.ConversationID != 0 {
			return link, view, errInboxFollowupSource
		}
		scope, err := c.newChatSelectionScope(profile)
		if err != nil {
			return link, view, err
		}
		if !scope.person(link.ID) {
			return link, view, errInboxFollowupSource
		}
		title, exists, err := c.reads.PersonDisplayName(ctx, link.ID)
		if err != nil {
			return link, view, err
		}
		ids, err := c.reads.PersonIdentities(ctx, link.ID)
		if err != nil {
			return link, view, err
		}
		if !exists || len(ids) == 0 {
			return link, view, errInboxFollowupSource
		}
		exact := make([]string, 0, len(ids))
		for _, id := range ids {
			raw, _ := json.Marshal([]string{id.Network, id.NativeID})
			exact = append(exact, string(raw))
		}
		slices.Sort(exact)
		anchor = followupSourceFingerprint("person identities", strings.Join(exact, "\n"))
		view.Title = title
	case "tracking":
		target, err := c.reads.FollowupTrackingTarget(ctx, members, profile, link.ID)
		if err != nil {
			return link, view, err
		}
		if target == nil || link.Anchor == "" && link.ConversationID != 0 && link.ConversationID != target.ConversationID {
			return link, view, errInboxFollowupSource
		}
		anchor = target.Anchor
		view.ConversationID, link.ConversationID, view.Title = target.ConversationID, target.ConversationID, target.Title
	default:
		return link, view, errInboxFollowupSource
	}
	if link.Anchor != "" && anchor != link.Anchor {
		return link, view, errInboxFollowupSource
	}
	link.Anchor = anchor
	if key := c.muxAILinkKey(ctx, false); key != nil {
		view.Link = typedFollowupToken(profile, link).url(key)
	}

	return link, view, nil
}

func typedFollowupToken(profile string, l store.InboxFollowupLink) muxAILink {
	return muxAILink{Profile: profile, Chat: l.ConversationID, Kind: l.Kind, Target: l.ID, FollowupAnchor: l.Anchor}
}

func (c *Core) openTypedFollowupLink(ctx context.Context, token muxAILink) (any, error) {
	if c.checkCompareProfile(ctx, token.Profile) != nil {
		return nil, errMuxAILinkUnavailable
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return nil, errMuxAILinkUnavailable
	}
	anchor := store.InboxFollowupLink{Kind: token.Kind, ID: token.Target, ConversationID: token.Chat, Anchor: token.FollowupAnchor}
	_, v, err := c.resolveFollowupLink(ctx, members, token.Profile, anchor)
	if err != nil || c.checkCompareProfile(ctx, token.Profile) != nil {
		return nil, errMuxAILinkUnavailable
	}
	switch v.Kind {
	case "person":
		return muxAILinkDestination{PersonID: v.ID}, nil
	case "chat":
		return muxAILinkDestination{ConversationID: v.ID, Title: v.Title}, nil
	case "tracking":
		return muxAILinkDestination{ConversationID: v.ConversationID, Title: v.Title, TrackingSourceID: v.ID}, nil
	case "message", "email", "event":
		it, err := c.reads.AnalyzerUnredactedItem(ctx, v.ID)
		if err != nil || it == nil || it.ConversationID != v.ConversationID || it.Kind != v.Kind {
			return nil, errMuxAILinkUnavailable
		}
		return muxAILinkDestination{ConversationID: v.ConversationID, Title: v.Title,
			Item: &store.Item{ID: it.ID, Kind: it.Kind, ConversationID: it.ConversationID, TS: it.TS}}, nil
	default:
		return nil, errMuxAILinkUnavailable
	}
}

func (c *Core) followupModelVisible(ctx context.Context, members *store.Membership, profile string, f store.InboxFollowup) (bool, error) {
	for _, src := range f.Sources {
		if _, err := c.followupEvidence(ctx, members, profile, src, true); err != nil {
			if errors.Is(err, errInboxFollowupSource) {
				return false, nil
			}
			return false, err
		}
	}
	for _, link := range f.Links {
		if link.Anchor == "" {
			return false, nil
		}
		if _, _, err := c.resolveFollowupLink(ctx, members, profile, link); err != nil {
			if errors.Is(err, errInboxFollowupSource) {
				return false, nil
			}
			return false, err
		}
	}
	return true, nil
}

func (c *Core) getScopedFollowup(ctx context.Context, profile string, id int64) (store.InboxFollowup, error) {
	if profile == "" || c.receiptPolicy().Incognito {
		return store.InboxFollowup{}, store.ErrInboxFollowupMissing
	}
	if err := c.checkCompareProfile(ctx, profile); err != nil {
		return store.InboxFollowup{}, err
	}
	f, err := c.reads.InboxFollowup(ctx, profile, id)
	if err != nil {
		return f, err
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return f, err
	}
	visible, err := c.followupModelVisible(ctx, members, profile, f)
	if err != nil {
		return f, err
	}
	if !visible {
		return store.InboxFollowup{}, store.ErrInboxFollowupMissing
	}
	return f, c.checkCompareProfile(ctx, profile)
}

func (c *Core) followupCandidates(ctx context.Context, profile string) ([]store.InboxFollowupCandidate, error) {
	out := make([]store.InboxFollowupCandidate, 0)
	if profile == "" || c.receiptPolicy().Incognito {
		return out, nil
	}
	if err := c.checkCompareProfile(ctx, profile); err != nil {
		return nil, err
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := c.reads.InboxFollowups(ctx, profile, false, "", 0, 0, 100)
	if err != nil {
		return nil, err
	}
	for _, f := range rows {
		visible, err := c.followupModelVisible(ctx, members, profile, f)
		if err != nil {
			return nil, err
		}
		if visible {
			out = append(out, store.InboxFollowupCandidate{ID: f.ID, Title: f.Title, Summary: f.Summary})
		}
	}
	return out, c.checkCompareProfile(ctx, profile)
}

func (c *Core) projectFollowupTimeline(ctx context.Context, members *store.Membership, profile string, view *inboxFollowupView, detail bool) error {
	limit := 1
	if detail {
		limit = 101
	}
	cursor, entries, err := c.reads.InboxFollowupTimeline(ctx, profile, view.ID, view.Revision, limit)
	if err != nil {
		return err
	}
	view.ReadThroughRevision = cursor
	view.Timeline = make([]inboxFollowupEntryView, 0)
	if detail && len(entries) == limit {
		view.TimelineHasMore = true
		entries = entries[:limit-1]
	}

	for _, e := range entries {
		unread := e.Sequence > cursor
		view.Unread = view.Unread || unread
		row, err := c.projectFollowupEntry(ctx, members, profile, e, detail || unread)
		if err != nil {
			return err
		}
		if detail && e.IsCreation() {
			if err := c.projectFollowupCreation(ctx, members, profile, view.ID, &row); err != nil {
				return err
			}
		}
		if view.LatestEntry == nil {
			peek := row
			peek.Result, peek.ApprovalID, peek.Links = "", "", nil
			peek.Creation = nil
			peek.Text, peek.Reason, peek.Title = followupPeek(peek.Text), followupPeek(peek.Reason), followupPeek(peek.Title)
			if peek.Kind == "compaction" && peek.Text != "" {
				peek.Text = "Earlier messages summarized for the model"
			}
			if !unread {
				peek.Text, peek.Reason, peek.Title = "", "", ""
			}
			view.LatestEntry = &peek
		}
		if detail {
			view.Timeline = append(view.Timeline, row)
		}
	}
	slices.Reverse(view.Timeline)
	return nil
}

func (c *Core) projectFollowupEntry(ctx context.Context, members *store.Membership, profile string, entry store.InboxFollowupEntry, resolveLinks bool) (inboxFollowupEntryView, error) {
	row := inboxFollowupEntryView{InboxFollowupEntry: entry}
	if entry.IsCreation() {
		row.Status = "matter_created"
	}
	if resolveLinks && !c.receiptPolicy().Incognito {
		for _, link := range entry.Links {
			if link.Anchor == "" {
				continue
			}
			_, visible, err := c.resolveFollowupLink(ctx, members, profile, link)
			if errors.Is(err, errInboxFollowupSource) {
				continue
			}
			if err != nil {
				return row, err
			}
			row.Links = append(row.Links, visible)
		}
	}
	if len(row.Links) != len(entry.Links) || c.receiptPolicy().Incognito {
		row.Text, row.Reason, row.Result, row.ApprovalID = "", "", "", ""
		row.Links = nil
	}
	if len(row.Links) > 0 {
		row.Title = row.Links[0].Title
	}
	if entry.Kind == "compaction" {
		row.Result = ""
	}
	return row, nil
}

func (c *Core) projectFollowupCreation(ctx context.Context, members *store.Membership, profile string, id int64, row *inboxFollowupEntryView) error {
	if row.Text == "" || c.receiptPolicy().Incognito {
		return nil
	}
	initial, err := c.reads.InboxFollowupCreation(ctx, profile, id, row.Text)
	if err != nil || initial == nil {
		return err
	}
	if len(initial.Sources)+len(initial.Links) > store.InboxFollowupEntryLinkLimit ||
		utf8.RuneCountInString(initial.Content) > followupContentLimit ||
		utf8.RuneCountInString(initial.Summary) > followupSummaryLimit ||
		utf8.RuneCountInString(initial.NextAction) > followupNextActionLimit {
		return nil
	}
	var links []inboxFollowupLinkView
	addLink := func(link inboxFollowupLinkView) {
		if link.Link != "" && !slices.ContainsFunc(links, func(seen inboxFollowupLinkView) bool {
			return seen.Kind == link.Kind && seen.ConversationID == link.ConversationID &&
				(seen.Kind == "tracking" || seen.ID == link.ID)
		}) {
			links = append(links, link)
		}
	}
	for _, source := range initial.Sources {
		if source.AccountID == "" || source.ChatNativeID == "" || source.ItemID != 0 && source.ItemNativeID == "" {
			return nil
		}
		e, err := c.followupEvidence(ctx, members, profile, source, false)
		if errors.Is(err, errInboxFollowupSource) || err == nil && e.kind == "" {
			return nil
		}
		if err != nil {
			return err
		}
		id := e.ItemID
		if e.kind == "chat" {
			id = e.ConversationID
		}
		addLink(inboxFollowupLinkView{Kind: e.kind, ID: id, ConversationID: e.ConversationID, Title: e.Title, Link: e.Link})
	}
	for _, ref := range initial.Links {
		if ref.Anchor == "" {
			return nil
		}
		resolved, link, err := c.resolveFollowupLink(ctx, members, profile, ref)
		if errors.Is(err, errInboxFollowupSource) {
			return nil
		}
		if err != nil {
			return err
		}
		if link.Link == "" {
			if key := c.muxAILinkKey(ctx, true); key != nil {
				link.Link = typedFollowupToken(profile, resolved).url(key)
			}
		}
		addLink(link)
	}
	if c.receiptPolicy().Incognito {
		return nil
	}
	if initial.Content != "" || initial.Summary != "" || initial.NextAction != "" {
		row.Creation = &inboxFollowupCreationView{Content: initial.Content, Summary: initial.Summary, NextAction: initial.NextAction}
	}
	row.Links = links
	return nil
}

type inboxFollowupTimelinePage struct {
	Entries []inboxFollowupEntryView `json:"entries"`
	HasMore bool                     `json:"has_more"`
}

func (c *Core) followupTimelinePage(ctx context.Context, members *store.Membership, profile string, id, before int64) (*inboxFollowupTimelinePage, error) {
	if before < 1 {
		return nil, errors.New("select an earlier Matter timeline page")
	}
	row, err := c.reads.InboxFollowup(ctx, profile, id)
	if err != nil {
		return nil, err
	}
	const pageSize = 40
	_, rows, err := c.reads.InboxFollowupTimelineBefore(ctx, profile, id, row.Revision, before, pageSize+1)
	if err != nil {
		return nil, err
	}
	page := make([]inboxFollowupEntryView, 0, min(len(rows), pageSize))
	for _, entry := range rows[:min(len(rows), pageSize)] {
		view, err := c.projectFollowupEntry(ctx, members, profile, entry, true)
		if err != nil {
			return nil, err
		}
		if entry.IsCreation() {
			if err := c.projectFollowupCreation(ctx, members, profile, id, &view); err != nil {
				return nil, err
			}
		}
		page = append(page, view)
	}
	return &inboxFollowupTimelinePage{Entries: page, HasMore: len(rows) > pageSize}, c.checkCompareProfile(ctx, profile)
}

func followupPeek(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	runes := []rune(value)
	if len(runes) > 160 {
		return string(runes[:160]) + "…"
	}
	return value
}

func (c *Core) followupAvatarView(ctx context.Context, members *store.Membership, profile string, a *store.InboxFollowupAvatar) (*inboxFollowupAvatarView, error) {
	if a == nil {
		return nil, nil
	}
	view := &inboxFollowupAvatarView{InboxFollowupAvatar: *a}
	if a.Link == nil {
		return view, nil
	}
	if a.Link.Anchor == "" {
		return nil, nil
	}
	_, v, err := c.resolveFollowupLink(ctx, members, profile, *a.Link)
	if errors.Is(err, errInboxFollowupSource) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	view.Link = &store.InboxFollowupLink{Kind: v.Kind, ID: v.ID, ConversationID: v.ConversationID}
	view.Title = followupPeek(v.Title)
	var pic string
	switch v.Kind {
	case "event":
		it, err := c.reads.GetItem(ctx, v.ID)
		if err != nil {
			return nil, err
		}
		if p, ok := eventPayload(it); ok {
			view.EventType, view.AllDay = p.EventType, p.AllDay
		}
	case "person":
		identities, err := c.reads.PersonIdentities(ctx, v.ID)
		if err != nil {
			return nil, err
		}
		if len(identities) > 0 {
			pic, err = c.reads.PersonAvatarOfIdentity(ctx, identities[0].ID)
			if err != nil {
				return nil, err
			}
		}
	case "chat":
		cv, err := c.reads.GetConversation(ctx, v.ConversationID)
		if err != nil {
			return nil, err
		}
		if cv != nil {
			pic = cv.Avatar
		}
	}
	if pic != "" && c.blobs != nil {
		if path, err := c.blobs.PathFor(id.ContentURIString(pic)); err == nil {
			if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
				view.PictureURI = pic
			}
		}
	}
	return view, nil
}

const (
	followupContentLimit    = 16000
	followupSummaryLimit    = 280
	followupNextActionLimit = 1000
)

func (c *Core) applyFollowupFields(ctx context.Context, members *store.Membership, profile string, f *store.InboxFollowup, p inboxFollowupParams, ts int64) error {
	for _, field := range []struct {
		in       *string
		out      *string
		max      int
		required bool
	}{
		{p.TitleEdit, &f.Title, 200, true}, {p.Content, &f.Content, followupContentLimit, false},
		{p.Summary, &f.Summary, followupSummaryLimit, false}, {p.NextAction, &f.NextAction, followupNextActionLimit, false},
	} {
		if field.in == nil {
			continue
		}
		value := strings.TrimSpace(*field.in)
		if (field.required && value == "") || utf8.RuneCountInString(value) > field.max {
			return errors.New("invalid follow-up text")
		}
		*field.out = value
	}
	if p.Status != "" {
		switch p.Status {
		case "open", "waiting":
			f.ClosedTS = 0
		case "done", "dismissed":
			if f.ClosedTS == 0 {
				f.ClosedTS = ts
			}
		default:
			return errors.New("invalid follow-up status")
		}
		f.Status = p.Status
	}
	if p.Avatar != nil {
		a := *p.Avatar
		switch a.Kind {
		case "none":
			f.Avatar = nil
			return nil
		case "theme", "explicit":
			if !slices.Contains([]string{"blue", "green", "purple", "orange", "pink", "gray"}, a.Value) || a.Link != nil {
				return errors.New("invalid follow-up avatar")
			}
		case "linked":
			if a.Link == nil || a.Value != "" {
				return errors.New("select a linked avatar")
			}
			link := *a.Link
			link.Anchor = ""
			v, _, err := c.resolveFollowupLink(ctx, members, profile, link)
			if err != nil {
				return err
			}
			attached := slices.Contains(f.Links, v)
			if !attached && (v.Kind == "chat" || v.Kind == "message" || v.Kind == "email") {
				itemID := v.ID
				if v.Kind == "chat" {
					itemID = 0
				}
				attached = slices.ContainsFunc(f.Sources, func(src store.InboxFollowupSource) bool {
					return src.ConversationID == v.ConversationID && src.ItemID == itemID
				})
			}
			if !attached {
				return errors.New("select an attached follow-up link")
			}
			a.Link = &v
		default:
			return errors.New("invalid follow-up avatar")
		}
		f.Avatar = &a
	}
	return nil
}

func (c *Core) mutateFollowupLink(ctx context.Context, members *store.Membership, profile string, f *store.InboxFollowup, p inboxFollowupParams) error {
	if p.Link == nil || p.Link.ID <= 0 {
		return errInboxFollowupSource
	}
	link := *p.Link
	link.Anchor = ""
	if link.Kind == "tracking" {
		return c.mutateFollowupTrackingLink(ctx, members, profile, f, link, p.Remove)
	}
	if link.Kind == "chat" {
		link.ConversationID = link.ID
	}
	if link.Kind == "chat" || link.Kind == "message" || link.Kind == "email" {
		itemID := link.ID
		if link.Kind == "chat" {
			itemID = 0
		}
		if link.ConversationID <= 0 {
			return errInboxFollowupSource
		}
		matchesSource := func(src store.InboxFollowupSource) bool {
			return src.ItemID == itemID && src.ConversationID == link.ConversationID
		}
		if p.Remove {
			f.Sources = slices.DeleteFunc(f.Sources, matchesSource)
			if f.Avatar != nil && f.Avatar.Link != nil && f.Avatar.Link.Kind == link.Kind &&
				f.Avatar.Link.ID == link.ID && f.Avatar.Link.ConversationID == link.ConversationID {
				f.Avatar = nil
			}
			return nil
		}
		src := store.InboxFollowupSource{ConversationID: link.ConversationID, ItemID: itemID}
		ev, err := c.followupEvidence(ctx, members, profile, src, true)
		if err != nil {
			return err
		}
		if ev.kind != link.Kind {
			return errInboxFollowupSource
		}
		src.AccountID, src.ChatNativeID, src.ItemNativeID = ev.AccountID, ev.chatNativeID, ev.itemNativeID
		if i := slices.IndexFunc(f.Sources, matchesSource); i >= 0 {
			if f.Sources[i] != src {
				return errInboxFollowupSource
			}
			return nil
		}
		if len(f.Sources) >= 32 {
			return errors.New("a follow-up supports up to 32 chat and message links")
		}
		f.Sources = append(f.Sources, src)
		return nil
	}
	match := func(old store.InboxFollowupLink) bool {
		return old.Kind == link.Kind && old.ID == link.ID && (link.ConversationID == 0 || old.ConversationID == link.ConversationID)
	}
	if p.Remove {
		if f.Avatar != nil && f.Avatar.Link != nil && match(*f.Avatar.Link) {
			f.Avatar = nil
		}
		f.Links = slices.DeleteFunc(f.Links, match)
		return nil
	}
	resolved, _, err := c.resolveFollowupLink(ctx, members, profile, link)
	if err != nil {
		return err
	}
	if i := slices.IndexFunc(f.Links, match); i >= 0 {
		if f.Links[i] != resolved {
			return errInboxFollowupSource
		}
		return nil
	}
	if len(f.Links) >= 16 {
		return fmt.Errorf("a follow-up supports up to %d links", 16)
	}
	f.Links = append(f.Links, resolved)
	return nil
}

func (c *Core) nativeFollowupMany(ctx context.Context, members *store.Membership, profile string, ids []int64) ([]inboxFollowupView, error) {
	if len(ids) > 25 {
		return nil, errors.New("too many follow-up IDs")
	}
	out := make([]inboxFollowupView, 0, len(ids))
	seen := make(map[int64]bool)
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		f, err := c.reads.InboxFollowup(ctx, profile, id)
		if errors.Is(err, store.ErrInboxFollowupMissing) || errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		v, err := c.followupView(ctx, members, profile, f, false)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}
