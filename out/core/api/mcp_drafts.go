package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"most/core/mcpserver"
	"most/core/muxai"
	"most/core/prompts"
	tb "most/core/toolbroker"
)

// Local drafts owned by an MCP client or agent session (mcp-server.md "Tool catalog"). They live
// in the MCP server's own database and never reach a provider.

const mcpDraftMax = 20000

func (c *Core) mcpDraftDB() (*mcpserver.DB, error) {
	srv, err := c.mcpServer()
	if err != nil {
		return nil, mcpToolFailure("shared/draft", tb.ErrTemporarilyUnavailable, "drafts_are_unavailable", nil)
	}
	return srv.DB(), nil
}

func draftOwner(call *tb.Call) string {
	return mcpserver.DraftOwner(string(call.Source), call.SessionID)
}

func draftRecord(d *mcpserver.Draft, profile string) tb.Record {
	f, _ := json.Marshal(map[string]any{"draft_id": idStr(d.ID), "kind": d.Kind, "route_ref": d.RouteRef, "revision": d.Revision})
	return tb.Record{Trust: tb.TrustUntrusted, Kind: "draft", ProfileID: profile, ItemID: idStr(d.ID), Subject: d.Subject,
		Body: d.Body, Time: d.Updated.UnixMilli(), Fields: f}
}

func assistantDraftAction(scope tb.Scope) func(*tb.Call) []tb.Scope {
	return func(call *tb.Call) []tb.Scope {
		if call.Source != tb.SourceMuxAI {
			return nil
		}
		return []tb.Scope{scope}
	}
}

func (c *Core) registerMuxDraftTools(b *tb.Broker) {
	listDraftsPrompt := prompts.MustTool("mux__list_drafts")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.list_drafts", Group: tb.GroupRead, Title: "List drafts", Scopes: []tb.Scope{tb.ScopeDrafts}, Annotations: readOnly,
		Description: listDraftsPrompt.Description,
		Input:       listDraftsPrompt.Input,
		Run:         c.mcpListDrafts,
	})
	getDraftPrompt := prompts.MustTool("mux__get_draft")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.get_draft", Group: tb.GroupRead, Title: "Get draft", Scopes: []tb.Scope{tb.ScopeDrafts}, Annotations: readOnly,
		Description: getDraftPrompt.Description,
		Input:       getDraftPrompt.Input,
		Run:         c.mcpGetDraft,
	})
	saveDraftPrompt := prompts.MustTool("mux__save_draft")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.save_draft", Group: tb.GroupLocal, Title: "Save draft", Scopes: []tb.Scope{tb.ScopeDraftsWrite}, Approval: tb.ApprovalAgent,
		Description:  saveDraftPrompt.Description,
		Input:        saveDraftPrompt.Input,
		Run:          c.mcpSaveDraft,
		Prepare:      c.prepareSaveDraft,
		ActionScopes: assistantDraftAction(muxai.ScopeAssistantDraftSave),
		Execute: func(ctx context.Context, call *tb.Call, _ *tb.Review) (*tb.Result, error) {
			return c.mcpSaveDraft(ctx, call)
		},
	})
	deleteDraftPrompt := prompts.MustTool("mux__delete_draft")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.delete_draft", Group: tb.GroupLocal, Title: "Delete draft", Scopes: []tb.Scope{tb.ScopeDraftsWrite}, Approval: tb.ApprovalAgent,
		Annotations:  tb.Annotations{Destructive: true},
		Description:  deleteDraftPrompt.Description,
		Input:        deleteDraftPrompt.Input,
		Run:          c.mcpDeleteDraft,
		ActionScopes: assistantDraftAction(muxai.ScopeAssistantDraftDelete),
		Prepare: func(ctx context.Context, call *tb.Call) (*tb.Review, error) {
			return &tb.Review{Summary: mcpToolReview("mux__delete_draft", nil)}, nil
		},
		Execute: func(ctx context.Context, call *tb.Call, _ *tb.Review) (*tb.Result, error) {
			return c.mcpDeleteDraft(ctx, call)
		},
	})
}

func (c *Core) mcpListDrafts(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID string `json:"profile_id"`
		Kind      string `json:"kind"`
		tb.Page
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	db, err := c.mcpDraftDB()
	if err != nil {
		return nil, err
	}
	var after int64
	if in.Cursor != "" {
		if err := call.OpenCursor(in.Cursor, &after); err != nil {
			return nil, err
		}
	}
	ds, err := db.Drafts(ctx, draftOwner(call), call.Profile, in.Kind, after, in.Size()+1)
	if err != nil {
		return nil, mcpToolFailure("mux__list_drafts", tb.ErrTemporarilyUnavailable, "drafts_are_unavailable", nil)
	}
	r := &tb.Result{}
	if len(ds) > in.Size() {
		ds = ds[:in.Size()]
		if r.NextCursor, err = call.SealCursor(ds[len(ds)-1].ID); err != nil {
			return nil, err
		}
	}
	for _, d := range ds {
		r.Records = append(r.Records, draftRecord(d, call.Profile))
	}
	return r, mcpToolData(r, "mux__list_drafts", "success", map[string]any{"count": len(ds)})
}

func (c *Core) mcpGetDraft(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID string `json:"profile_id"`
		DraftID   string `json:"draft_id"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	d, err := c.ownDraft(ctx, call, in.DraftID)
	if err != nil {
		return nil, err
	}
	return &tb.Result{Records: []tb.Record{draftRecord(d, call.Profile)}}, nil
}

func (c *Core) ownDraft(ctx context.Context, call *tb.Call, draftID string) (*mcpserver.Draft, error) {
	id, err := parseID(draftID, "draft")
	if err != nil {
		return nil, err
	}
	db, err := c.mcpDraftDB()
	if err != nil {
		return nil, err
	}
	d, err := db.Draft(ctx, draftOwner(call), call.Profile, id)
	if err != nil {
		return nil, mcpToolFailure("shared/draft", tb.ErrTemporarilyUnavailable, "drafts_are_unavailable", nil)
	}
	if d == nil {
		return nil, mcpToolFailure("shared/draft", tb.ErrNotFound, "no_such_draft", nil)
	}
	return d, nil
}

type saveDraftArgs struct {
	ProfileID        string `json:"profile_id"`
	Kind             string `json:"kind"`
	Body             string `json:"body"`
	RouteRef         string `json:"route_ref"`
	Subject          string `json:"subject"`
	DraftID          string `json:"draft_id"`
	ExpectedRevision int64  `json:"expected_revision"`
}

func (c *Core) checkSaveDraft(ctx context.Context, call *tb.Call) (*saveDraftArgs, error) {
	var in saveDraftArgs
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	if in.Kind != "message" && in.Kind != "email" {
		return nil, mcpToolFailure("mux__save_draft", tb.ErrInvalidArgument, "kind_must_be_message_or", nil)
	}
	if strings.TrimSpace(in.Body) == "" || !utf8.ValidString(in.Body) || len([]rune(in.Body)) > mcpDraftMax {
		return nil, mcpToolFailure("mux__save_draft", tb.ErrInvalidArgument, "body_length", map[string]any{"limit": mcpDraftMax})
	}
	if len([]rune(in.Subject)) > 300 {
		return nil, mcpToolFailure("mux__save_draft", tb.ErrInvalidArgument, "subject_is_too_long", nil)
	}
	if in.RouteRef != "" {
		chat, ok := strings.CutPrefix(in.RouteRef, "chat:")
		if !ok {
			return nil, mcpToolFailure("mux__save_draft", tb.ErrInvalidArgument, "invalid_route_reference", nil)
		}
		s, err := c.mcpScopeFor(ctx, call)
		if err != nil {
			return nil, err
		}
		if _, err := c.scopedConv(ctx, s, chat); err != nil {
			return nil, err
		}
	}
	if in.DraftID != "" && in.ExpectedRevision <= 0 {
		return nil, mcpToolFailure("mux__save_draft", tb.ErrInvalidArgument, "revision_required", nil)
	}
	return &in, nil
}

func (c *Core) prepareSaveDraft(ctx context.Context, call *tb.Call) (*tb.Review, error) {
	in, err := c.checkSaveDraft(ctx, call)
	if err != nil {
		return nil, err
	}
	d, _ := json.Marshal(map[string]any{"action": "save_draft", "kind": in.Kind, "route_ref": in.RouteRef,
		"subject": in.Subject, "body": in.Body})
	return &tb.Review{Summary: mcpToolReview("mux__save_draft", map[string]any{"kind": in.Kind}), Detail: d}, nil
}

func (c *Core) mcpSaveDraft(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	in, err := c.checkSaveDraft(ctx, call)
	if err != nil {
		return nil, err
	}
	db, err := c.mcpDraftDB()
	if err != nil {
		return nil, err
	}
	d := &mcpserver.Draft{Profile: call.Profile, Kind: in.Kind, RouteRef: in.RouteRef, Subject: in.Subject, Body: in.Body}
	if in.DraftID != "" {
		if d.ID, err = parseID(in.DraftID, "draft"); err != nil {
			return nil, err
		}
	}
	saved, err := db.SaveDraft(ctx, draftOwner(call), d, in.ExpectedRevision, c.now())
	switch {
	case errors.Is(err, mcpserver.ErrRevision):
		return nil, mcpToolFailure("mux__save_draft", tb.ErrStaleReview, "draft_revision_mismatch", nil)
	case err != nil && strings.HasPrefix(err.Error(), "too many drafts"):
		return nil, mcpToolFailure("mux__save_draft", tb.ErrRateLimited, "too_many_drafts_delete_some", nil)
	case err != nil:
		return nil, mcpToolFailure("mux__save_draft", tb.ErrTemporarilyUnavailable, "draft_was_not_saved", nil)
	}
	r := &tb.Result{}
	return r, mcpToolData(r, "mux__save_draft", "success", map[string]any{"draft_id": idStr(saved.ID), "revision": saved.Revision})
}

func (c *Core) mcpDeleteDraft(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID        string `json:"profile_id"`
		DraftID          string `json:"draft_id"`
		ExpectedRevision int64  `json:"expected_revision"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	id, err := parseID(in.DraftID, "draft")
	if err != nil {
		return nil, err
	}
	db, err := c.mcpDraftDB()
	if err != nil {
		return nil, err
	}
	err = db.DeleteDraft(ctx, draftOwner(call), call.Profile, id, in.ExpectedRevision)
	switch {
	case errors.Is(err, mcpserver.ErrRevision):
		return nil, mcpToolFailure("mux__delete_draft", tb.ErrStaleReview, "draft_revision_mismatch", nil)
	case err != nil:
		return nil, mcpToolFailure("shared/draft", tb.ErrTemporarilyUnavailable, "drafts_are_unavailable", nil)
	}
	r := &tb.Result{}
	return r, mcpToolData(r, "mux__delete_draft", "success", nil)
}
