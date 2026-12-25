package api

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"most/core/prompts"
	"most/core/store"
	"most/core/toolbroker"
)

type matterBackgroundKey struct{}

type matterBackgroundGrant struct {
	profile  string
	refs     []store.AnalyzerRef
	validate func(context.Context) error
}

func withMatterBackground(ctx context.Context, profile string, refs []store.AnalyzerRef, validate func(context.Context) error) context.Context {
	return context.WithValue(ctx, matterBackgroundKey{}, matterBackgroundGrant{profile, slices.Clone(refs), validate})
}

func matterIncomingRef(ctx context.Context, itemID, conversationID int64) (store.AnalyzerRef, bool) {
	grant, _ := ctx.Value(matterBackgroundKey{}).(matterBackgroundGrant)
	for _, ref := range grant.refs {
		if ref.ItemID == itemID && ref.ConversationID == conversationID {
			return ref, true
		}
	}
	return store.AnalyzerRef{}, false
}

func (c *Core) checkMatterAccess(ctx context.Context, call *toolbroker.Call) error {
	if c.receiptPolicy().Incognito || !c.muxFollowupContextAllowed() {
		return toolbroker.Errorf(toolbroker.ErrDenied, "Matter access is off")
	}
	if call.Source == toolbroker.SourceMuxAIBackground {
		grant, _ := ctx.Value(matterBackgroundKey{}).(matterBackgroundGrant)
		if grant.profile != call.Profile || len(grant.refs) == 0 || grant.validate == nil ||
			!call.Grant.HasScope(toolbroker.ScopeMatterBackground) {
			return toolbroker.Errorf(toolbroker.ErrDenied, "incoming Matter access is unavailable")
		}
		if err := grant.validate(ctx); err != nil {
			return toolbroker.Errorf(toolbroker.ErrDenied, "incoming Matter access changed")
		}
	}
	return c.checkCompareProfile(ctx, call.Profile)
}

func (c *Core) matterLinkAccountAllowed(ctx context.Context, members *store.Membership, call *toolbroker.Call, link store.InboxFollowupLink) (bool, error) {
	if link.Kind == "tracking" {
		tracking, err := c.reads.FollowupTrackingTarget(ctx, members, call.Profile, link.ID)
		if err != nil || tracking == nil {
			return false, err
		}
		for _, original := range tracking.Sources {
			allowed, err := c.matterLinkAccountAllowed(ctx, members, call, store.InboxFollowupLink{ConversationID: original.ConversationID})
			if err != nil || !allowed {
				return false, err
			}
		}
		return len(tracking.Sources) > 0, nil
	}
	if link.ConversationID == 0 {
		return true, nil
	}
	conv, err := c.reads.GetConversation(ctx, link.ConversationID)
	if err != nil || conv == nil || !call.AccountAllowed(conv.Network, conv.AccountID) {
		return false, err
	}
	if call.Source == toolbroker.SourceMuxAIBackground {
		return analyzerSourceAllowed(ctx, c.reads, members, call.Profile, conv)
	}
	return true, nil
}

func (c *Core) matterLinks(ctx context.Context, members *store.Membership, call *toolbroker.Call, row store.InboxFollowup) ([]modelFollowupLink, error) {
	links, err := c.followupContextLinks(ctx, members, call.Profile, row)
	if err != nil {
		return nil, err
	}
	out := make([]modelFollowupLink, 0, len(links))
	for _, link := range links {
		ok, err := c.matterLinkAccountAllowed(ctx, members, call, link)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, store.ErrInboxFollowupMissing
		}
		out = append(out, modelFollowupLink{link.Kind, link.ID, link.ConversationID})
	}
	return out, nil
}

func (c *Core) getMatter(ctx context.Context, members *store.Membership, call *toolbroker.Call, id int64) (store.InboxFollowup, []modelFollowupLink, error) {
	if target := c.muxFollowupTarget(call.SessionID); id <= 0 || target != 0 && target != id {
		return store.InboxFollowup{}, nil, store.ErrInboxFollowupMissing
	}
	row, err := c.getScopedFollowup(ctx, call.Profile, id)
	if err != nil {
		return row, nil, err
	}
	links, err := c.matterLinks(ctx, members, call, row)
	return row, links, err
}

func (c *Core) muxGetMatters(ctx context.Context, call *toolbroker.Call) (*toolbroker.Result, error) {
	var params struct {
		Profile string  `json:"profile_id"`
		IDs     []int64 `json:"ids"`
	}
	if err := call.Decode(&params); err != nil {
		return nil, err
	}
	if len(params.IDs) == 0 || len(params.IDs) > 8 {
		return nil, toolbroker.Errorf(toolbroker.ErrInvalidArgument, "provide one to eight exact Matter IDs")
	}
	if err := c.checkMatterAccess(ctx, call); err != nil {
		return nil, err
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0, len(params.IDs))
	for _, id := range params.IDs {
		row, links, err := c.getMatter(ctx, members, call, id)
		if errors.Is(err, store.ErrInboxFollowupMissing) {
			return nil, toolbroker.Errorf(toolbroker.ErrNotFound, "Matter is unavailable")
		}
		if err != nil {
			return nil, err
		}
		view, err := c.matterModelDetails(ctx, members, call, row, links, len(params.IDs) == 1)
		if err != nil {
			return nil, err
		}
		rows = append(rows, view)
	}
	if err := c.checkMatterAccess(ctx, call); err != nil {
		return nil, err
	}
	return matterResult(rows)
}

func (c *Core) muxSearchMatters(ctx context.Context, call *toolbroker.Call) (*toolbroker.Result, error) {
	var params struct {
		Profile string `json:"profile_id"`
		Query   string `json:"query"`
		Closed  bool   `json:"closed"`
	}
	if err := call.Decode(&params); err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(params.Query) > 256 {
		return nil, toolbroker.Errorf(toolbroker.ErrInvalidArgument, "Matter query is too long")
	}
	if err := c.checkMatterAccess(ctx, call); err != nil {
		return nil, err
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := c.reads.SearchInboxFollowups(ctx, call.Profile, params.Closed, false, strings.ToLower(strings.TrimSpace(params.Query)), 0, 0, 0, 0, 100)
	if err != nil {
		return nil, err
	}
	found := make([]map[string]any, 0, 20)
	target := c.muxFollowupTarget(call.SessionID)
	for _, row := range rows {
		if target != 0 && target != row.ID {
			continue
		}
		visible, err := c.followupModelVisible(ctx, members, call.Profile, row)
		if err != nil {
			return nil, err
		}
		if !visible {
			continue
		}
		if _, err := c.matterLinks(ctx, members, call, row); errors.Is(err, store.ErrInboxFollowupMissing) {
			continue
		} else if err != nil {
			return nil, err
		}
		found = append(found, map[string]any{"id": row.ID, "title": row.Title, "status": row.Status, "summary": row.Summary})
		if len(found) == cap(found) {
			break
		}
	}
	if err := c.checkMatterAccess(ctx, call); err != nil {
		return nil, err
	}
	return matterResult(found)
}

func matterResult(value any) (*toolbroker.Result, error) {
	res := &toolbroker.Result{}
	err := res.SetData(value)
	return res, err
}

type matterEdit struct {
	Profile    string              `json:"profile_id"`
	ID         int64               `json:"id,omitempty"`
	Revision   int64               `json:"expected_revision,omitempty"`
	Title      *string             `json:"title,omitempty"`
	Content    *string             `json:"content,omitempty"`
	Summary    *string             `json:"summary,omitempty"`
	NextAction *string             `json:"next_action,omitempty"`
	Status     string              `json:"status,omitempty"`
	AppendNote string              `json:"append_note,omitempty"`
	AddLinks   []modelFollowupLink `json:"add_links,omitempty"`
}

func matterBackgroundFieldsAllowed(row store.InboxFollowup, edit matterEdit) bool {
	if edit.Status != "" && edit.Status != row.Status {
		return false
	}
	for _, field := range []struct {
		request  *string
		existing string
	}{{edit.Title, row.Title}, {edit.Content, row.Content}, {edit.Summary, row.Summary}, {edit.NextAction, row.NextAction}} {
		if field.existing != "" && field.request != nil && strings.TrimSpace(*field.request) != field.existing {
			return false
		}
	}
	return true
}

// directMatterEditInstruction derives local edit authority from the actual
// composer turn and its target. The broker and edit plan still revalidate the
// active grant, exact revision, fields and source anchors before writing.
func (c *Core) directMatterEditInstruction(call *toolbroker.Call) bool {
	if call.Source != toolbroker.SourceMuxAI {
		return false
	}
	target := c.muxFollowupTarget(call.SessionID)
	text, supplied := c.muxAITurnText(call.SessionID)
	if target == 0 || !supplied || strings.TrimSpace(text) == "" {
		return false
	}
	var edit matterEdit
	return call.Decode(&edit) == nil && edit.ID == target && edit.Revision > 0
}

type matterEditPlan struct {
	before, after store.InboxFollowup
	refs          []store.AnalyzerRef
	review        toolbroker.Review
}

func (c *Core) planMatterEdit(ctx context.Context, call *toolbroker.Call, create bool) (matterEditPlan, error) {
	var out matterEditPlan
	var edit matterEdit
	if err := call.Decode(&edit); err != nil {
		return out, err
	}
	if err := c.checkMatterAccess(ctx, call); err != nil {
		return out, err
	}
	if len(edit.AddLinks) > 8 || utf8.RuneCountInString(edit.AppendNote) > 1000 {
		return out, toolbroker.Errorf(toolbroker.ErrInvalidArgument, "at most eight new connections and one short progress note are allowed")
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return out, err
	}
	incoming := call.Source == toolbroker.SourceMuxAIBackground
	if create {
		if edit.Title == nil || edit.ID != 0 || edit.Revision != 0 || edit.Status != "" || edit.AppendNote != "" {
			return out, toolbroker.Errorf(toolbroker.ErrInvalidArgument, "provide the new Matter title and initial details")
		}
		if c.muxFollowupTarget(call.SessionID) != 0 {
			return out, toolbroker.Errorf(toolbroker.ErrDenied, "this turn is scoped to the existing Matter")
		}
		out.after.Status = "open"
	} else {
		if edit.ID <= 0 || edit.Revision <= 0 {
			return out, toolbroker.Errorf(toolbroker.ErrInvalidArgument, "provide the exact Matter ID and revision")
		}
		out.before, _, err = c.getMatter(ctx, members, call, edit.ID)
		if errors.Is(err, store.ErrInboxFollowupMissing) {
			return out, toolbroker.Errorf(toolbroker.ErrNotFound, "Matter is unavailable")
		}
		if err != nil {
			return out, err
		}
		if out.before.Revision != edit.Revision {
			return out, toolbroker.Errorf(toolbroker.ErrStaleReview, "Matter changed; read its latest revision")
		}
		if incoming && !matterBackgroundFieldsAllowed(out.before, edit) {
			return out, toolbroker.Errorf(toolbroker.ErrDenied, "incoming evidence can append progress and fill empty fields; existing fields and status are preserved")
		}
		out.after = out.before
		out.after.Sources = slices.Clone(out.before.Sources)
		out.after.Links = slices.Clone(out.before.Links)
	}
	if err := c.applyFollowupFields(ctx, members, call.Profile, &out.after, inboxFollowupParams{
		TitleEdit: edit.Title, Content: edit.Content, Summary: edit.Summary, NextAction: edit.NextAction, Status: edit.Status,
	}, c.now().UnixMilli()); err != nil {
		return out, toolbroker.Errorf(toolbroker.ErrInvalidArgument, "%s", err)
	}
	note := strings.TrimSpace(edit.AppendNote)
	if note != "" && !slices.Contains(strings.Split(out.after.Content, "\n\n"), note) {
		content := strings.TrimSpace(out.after.Content + "\n\n" + note)
		if err := c.applyFollowupFields(ctx, members, call.Profile, &out.after, inboxFollowupParams{Content: &content}, c.now().UnixMilli()); err != nil {
			return out, toolbroker.Errorf(toolbroker.ErrInvalidArgument, "Matter content limit reached")
		}
	}
	anchors := make([]store.InboxFollowupLink, 0, len(edit.AddLinks))
	views := make([]inboxFollowupLinkView, 0, len(edit.AddLinks))
	for _, requested := range edit.AddLinks {
		link := store.InboxFollowupLink{Kind: requested.Kind, ID: requested.ID, ConversationID: requested.ConversationID}
		if incoming && link.Kind != "tracking" {
			ref, exact := matterIncomingRef(ctx, link.ID, link.ConversationID)
			if !exact || link.Kind != "message" && link.Kind != "email" && link.Kind != "event" {
				return out, toolbroker.Errorf(toolbroker.ErrDenied, "use an exact source from this incoming turn")
			}
			out.refs = append(out.refs, ref)
		}
		anchor, view, err := c.resolveFollowupLink(ctx, members, call.Profile, link)
		if err != nil {
			return out, toolbroker.Errorf(toolbroker.ErrNotFound, "Matter connection is unavailable")
		}
		allowed, err := c.matterLinkAccountAllowed(ctx, members, call, anchor)
		if err != nil || !allowed {
			return out, toolbroker.Errorf(toolbroker.ErrNotFound, "Matter connection is unavailable")
		}
		if incoming && link.Kind == "tracking" {
			if err := c.checkIncomingMatterTrackingLink(ctx, members, call, anchor.ID); err != nil {
				return out, err
			}
		} else if anchor.ConversationID > 0 {
			out.review.Conversations = append(out.review.Conversations, idStr(anchor.ConversationID))
		}
		if err := c.mutateFollowupLink(ctx, members, call.Profile, &out.after, inboxFollowupParams{Link: &anchor}); err != nil {
			return out, toolbroker.Errorf(toolbroker.ErrInvalidArgument, "could not attach the exact Matter connection")
		}
		view.Link = ""
		views, anchors = append(views, view), append(anchors, anchor)
	}
	if incoming && len(out.refs) == 0 {
		return out, toolbroker.Errorf(toolbroker.ErrDenied, "a Matter change requires exact incoming evidence")
	}
	detail, err := json.Marshal(struct {
		matterEdit
		Links []inboxFollowupLinkView `json:"add_links,omitempty"`
	}{edit, views})
	if err != nil {
		return out, err
	}
	binding, err := json.Marshal(anchors)
	if err != nil {
		return out, err
	}
	out.review.Detail = detail
	out.review.Binding = followupSourceFingerprint(call.Profile, string(binding))
	out.review.Summary = "Update Matter: " + out.after.Title
	if create {
		out.review.Summary = "Create Matter: " + out.after.Title
	}
	return out, nil
}

func (c *Core) runMatterEdit(ctx context.Context, call *toolbroker.Call, reviewed *toolbroker.Review, create bool) (*toolbroker.Result, error) {
	plan, err := c.planMatterEdit(ctx, call, create)
	if err != nil {
		return nil, err
	}
	if plan.review.Binding != reviewed.Binding || !call.Grant.ConversationsAllowed(plan.review.Conversations) {
		return nil, toolbroker.Errorf(toolbroker.ErrStaleReview, "Matter connections changed")
	}
	saved := plan.before
	if create || !reflect.DeepEqual(plan.before.InboxFollowupState, plan.after.InboxFollowupState) {
		label := "Updated Matter"
		if create {
			label = "Created Matter"
		}
		if err := c.checkMatterAccess(ctx, call); err != nil {
			return nil, err
		}
		var wrote bool
		saved, wrote, err = c.Store.SaveMuxAIMatter(ctx, call.Profile, plan.after, c.now().UnixMilli(), label, plan.refs,
			func(reader *store.Store) error {
				if len(plan.refs) == 0 {
					return nil
				}
				members, err := reader.LoadMembership(ctx)
				if err != nil {
					return err
				}
				for _, ref := range plan.refs {
					item, err := analyzerCurrentItem(ctx, reader, call.Profile, members, ref)
					if err != nil || item == nil {
						return toolbroker.Errorf(toolbroker.ErrStaleReview, "incoming evidence changed")
					}
				}
				return nil
			})
		if errors.Is(err, store.ErrInboxFollowupRevision) {
			return nil, toolbroker.Errorf(toolbroker.ErrStaleReview, "Matter changed; read its latest revision")
		}
		if err != nil {
			return nil, err
		}
		if wrote {
			rememberMatterNoticeWrite(ctx, call, plan.before, saved, plan.refs)
			c.publishFollowupChanged(call.Profile, saved.ID, saved.Revision)
		}
	}
	res, err := matterResult(map[string]any{"id": saved.ID, "revision": saved.Revision})
	if err == nil {
		res.ReceiptSources = c.muxAIFollowupReceipt(ctx, call.Profile, saved)
	}
	return res, err
}

func (c *Core) registerMuxAIMatterTools() {
	b := c.muxAIBroker()
	register := func(name string, tool toolbroker.Tool) {
		prompt := prompts.MustTool("mux__" + name)
		tool.Name, tool.Description, tool.Input = "mux."+name, prompt.Description, prompt.Input
		tool.Matter = true
		b.MustRegister(toolbroker.RegistryMux, tool)
	}
	read := func(run func(context.Context, *toolbroker.Call) (*toolbroker.Result, error)) toolbroker.Tool {
		return toolbroker.Tool{Group: toolbroker.GroupRead, Annotations: toolbroker.Annotations{ReadOnly: true}, Run: run}
	}
	write := func(prepare func(context.Context, *toolbroker.Call) (*toolbroker.Review, error), execute func(context.Context, *toolbroker.Call, *toolbroker.Review) (*toolbroker.Result, error)) toolbroker.Tool {
		return toolbroker.Tool{Group: toolbroker.GroupLocal, Approval: toolbroker.ApprovalAlways, AlwaysCard: true,
			Scopes:     []toolbroker.Scope{toolbroker.ScopeMatterWrite},
			CardReason: "Review the exact local Matter change.", Prepare: prepare, Execute: execute}
	}
	edit := func(create bool) toolbroker.Tool {
		return write(func(ctx context.Context, call *toolbroker.Call) (*toolbroker.Review, error) {
			plan, err := c.planMatterEdit(ctx, call, create)
			return &plan.review, err
		}, func(ctx context.Context, call *toolbroker.Call, review *toolbroker.Review) (*toolbroker.Result, error) {
			return c.runMatterEdit(ctx, call, review, create)
		})
	}
	register("search_matters", read(c.muxSearchMatters))
	register("get_matters", read(c.muxGetMatters))
	register("create_matter", edit(true))
	update := edit(false)
	update.ExplicitMatterInstruction = c.directMatterEditInstruction
	register("update_matter", update)
	register("find_matter_tracking", read(c.muxFindMatterTracking))
	register("update_matter_tracking", write(c.prepareMatterTracking, c.applyMatterTracking))
}
