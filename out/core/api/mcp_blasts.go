package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"most/core/prompts"
	"most/core/store"
	tb "most/core/toolbroker"
)

// Blast reads for MCP (mcp-server.md "Tool catalog"). A Blast's audience is filtered to the
// client's grant: out-of-scope targets are left out without a count, and reply previews, which
// can come from any member's chat, are never returned.

func (c *Core) registerMuxBlastReadTools(b *tb.Broker) {
	listBlastsPrompt := prompts.MustTool("mux__list_blasts")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.list_blasts", Group: tb.GroupRead, Title: "List Blasts", Scopes: []tb.Scope{tb.ScopeBlasts}, Annotations: readOnly,
		Description: listBlastsPrompt.Description,
		Input:       listBlastsPrompt.Input,
		Run:         c.mcpListBlasts,
	})
	getBlastPrompt := prompts.MustTool("mux__get_blast")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.get_blast", Group: tb.GroupRead, Title: "Get Blast", Scopes: []tb.Scope{tb.ScopeBlasts}, Annotations: readOnly,
		Description: getBlastPrompt.Description,
		Input:       getBlastPrompt.Input,
		Run:         c.mcpGetBlast,
	})
}

type mcpBlastMember struct {
	PersonID  string `json:"person_id,omitempty"`
	ChatID    string `json:"chat_id"`
	RouteRef  string `json:"route_ref"`
	Network   string `json:"network"`
	AccountID string `json:"account_id"`
	Eligible  bool   `json:"eligible"`
}

// scopedBlastMembers keeps the members whose exact chat is inside the grant.
func (c *Core) scopedBlastMembers(ctx context.Context, s *mcpScope, group *store.BlastGroup) ([]mcpBlastMember, []string, error) {
	// A Blast saved in one profile belongs to that profile.
	if group.ProfileID != "" && s.call.Profile != store.EverythingProfile && group.ProfileID != s.call.Profile {
		return nil, nil, nil
	}
	rows, lanes, err := c.blastMemberRows(group, nil, nil)
	if err != nil {
		return nil, nil, mcpToolFailure("shared/blast", tb.ErrTemporarilyUnavailable, "blasts_are_unavailable", nil)
	}
	var out []mcpBlastMember
	var names []string
	for i, m := range rows {
		// The resolved lane names the exact chat; an address-only route has none and is left out.
		var convID int64
		if i < len(lanes) && lanes[i] != nil && lanes[i].AddressRoute == "" {
			convID = lanes[i].ConversationID
		}
		if convID == 0 {
			convID = m.ConversationID
		}
		if convID == 0 {
			convID = m.PreferredConversationID
		}
		if convID == 0 {
			continue
		}
		cv, err := c.reads.GetConversation(ctx, convID)
		if err != nil || cv == nil || !s.route(cv) {
			continue
		}
		bm := mcpBlastMember{ChatID: idStr(cv.ID), RouteRef: "chat:" + idStr(cv.ID), Network: cv.Network, AccountID: cv.AccountID, Eligible: m.Eligible}
		if m.PersonID != nil {
			bm.PersonID = idStr(*m.PersonID)
		}
		out = append(out, bm)
		names = append(names, m.Name)
	}
	return out, names, nil
}

func (c *Core) mcpListBlasts(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID string `json:"profile_id"`
		tb.Page
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	groups, err := c.reads.BlastGroups(ctx, 0)
	if err != nil {
		return nil, mcpToolFailure("mux__list_blasts", tb.ErrTemporarilyUnavailable, "blasts_are_unavailable", nil)
	}
	start := 0
	if in.Cursor != "" {
		if err := call.OpenCursor(in.Cursor, &start); err != nil {
			return nil, err
		}
	}
	type blast struct {
		BlastID string `json:"blast_id"`
		Members int    `json:"members_in_access"`
	}
	r := &tb.Result{}
	out := []blast{}
	for i, g := range groups {
		if i < start {
			continue
		}
		if len(out) == in.Size() {
			if r.NextCursor, err = call.SealCursor(i); err != nil {
				return nil, err
			}
			break
		}
		members, _, err := c.scopedBlastMembers(ctx, s, g)
		if err != nil {
			return nil, err
		}
		if len(members) == 0 {
			continue
		}
		out = append(out, blast{BlastID: idStr(g.ID), Members: len(members)})
		// The name is the user's own label, but it is still text, so it travels as a record.
		r.Records = append(r.Records, tb.Record{Trust: tb.TrustUntrusted, Kind: "blast", ProfileID: call.Profile,
			ItemID: idStr(g.ID), Subject: g.Name})
	}
	return r, mcpToolData(r, "mux__list_blasts", "success", map[string]any{"blasts": out})
}

func (c *Core) mcpGetBlast(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID string `json:"profile_id"`
		BlastID   string `json:"blast_id"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	id, err := parseID(in.BlastID, "Blast")
	if err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	group, err := c.readBlastGroup(id)
	if err != nil || group == nil {
		return nil, mcpToolFailure("mux__get_blast", tb.ErrNotFound, "no_such_blast", nil)
	}
	members, names, err := c.scopedBlastMembers(ctx, s, group)
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return nil, mcpToolFailure("mux__get_blast", tb.ErrNotFound, "no_such_blast", nil)
	}
	r := &tb.Result{Records: []tb.Record{{Trust: tb.TrustUntrusted, Kind: "blast", ProfileID: call.Profile,
		ItemID: idStr(group.ID), Subject: group.Name}}}
	for i, m := range members {
		r.Records = append(r.Records, tb.Record{Trust: tb.TrustUntrusted, Kind: "blast_member", ProfileID: call.Profile,
			NetworkID: m.Network, SourceAccountID: m.AccountID, ConversationID: m.ChatID, ItemID: m.PersonID,
			Sender: &tb.Sender{Name: names[i]}})
	}
	return r, mcpToolData(r, "mux__get_blast", "success", map[string]any{"blast_id": idStr(group.ID), "members": members})
}

// ---- reviewed Blast sends ----

// mcpSendBlast previews and sends a Blast through the composer's reviewed path; tests replace it.
func (c *Core) mcpSendBlast(groupID int64, body string) (int64, error) {
	c.mcp.mu.Lock()
	f := c.mcp.sendBlast
	c.mcp.mu.Unlock()
	if f != nil {
		return f(groupID, body)
	}
	pv, err := c.previewBlast(blastPreviewParams{ID: groupID, Body: body})
	if err != nil {
		return 0, err
	}
	if !pv.CanSend || pv.ReviewID == "" {
		return 0, errors.New("the Blast cannot be sent now")
	}
	b, err := c.sendReviewedBlast(blastActionParams{ID: groupID, ReviewID: pv.ReviewID})
	if err != nil || b == nil {
		return 0, err
	}
	return b.ID, nil
}

type blastSendRecipient struct {
	Name      string `json:"name"`
	Network   string `json:"network"`
	AccountID string `json:"account_id"`
	ChatID    string `json:"chat_id,omitempty"`
	Text      string `json:"text"`
}

type blastSendDetail struct {
	Action     string               `json:"action"`
	BlastID    string               `json:"blast_id"`
	Blast      string               `json:"blast"`
	Revision   int64                `json:"revision"`
	Body       string               `json:"body"`
	Recipients []blastSendRecipient `json:"recipients"`
	Warnings   []string             `json:"warnings,omitempty"`
	Seconds    int                  `json:"estimated_seconds"`
}

func (c *Core) registerMuxBlastWriteTools(b *tb.Broker) {
	blastSendPrompt := prompts.MustTool("mux__blast_send")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.blast_send", Group: tb.GroupSend, Title: "Send a Blast",
		Description: blastSendPrompt.Description,
		Scopes:      []tb.Scope{tb.ScopeBlasts, tb.ScopeBlastsSend},
		Approval:    tb.ApprovalAlways,
		Annotations: tb.Annotations{OpenWorld: true},
		Input:       blastSendPrompt.Input,
		Prepare: func(ctx context.Context, call *tb.Call) (*tb.Review, error) {
			d, err := c.resolveBlastSend(ctx, call)
			if err != nil {
				return nil, err
			}
			raw, _ := json.Marshal(d)
			summary := mcpToolReview("mux__blast_send", map[string]any{"count": len(d.Recipients)})
			rv := &tb.Review{Summary: summary, Detail: raw, ResultClass: "send_status"}
			for _, r := range d.Recipients {
				rv.Networks = append(rv.Networks, r.Network)
				if r.ChatID != "" {
					rv.Conversations = append(rv.Conversations, r.ChatID)
				}
			}
			return rv, nil
		},
		Execute: func(ctx context.Context, call *tb.Call, _ *tb.Review) (*tb.Result, error) {
			if !call.Approved {
				return nil, mcpToolFailure("mux__blast_send", tb.ErrApprovalRequired, "approval_required", nil)
			}
			d, err := c.resolveBlastSend(ctx, call)
			if err != nil {
				return nil, err
			}
			id, _ := parseID(d.BlastID, "Blast")
			bid, err := c.mcpSendBlast(id, d.Body)
			if err != nil {
				return nil, mcpToolFailure("mux__blast_send", tb.ErrTemporarilyUnavailable, "blast_was_not_sent", nil)
			}
			r := &tb.Result{}
			return r, mcpToolData(r, "mux__blast_send", "success", map[string]any{"broadcast_id": idStr(bid)})
		},
	})
}

func (c *Core) resolveBlastSend(ctx context.Context, call *tb.Call) (*blastSendDetail, error) {
	var in struct {
		ProfileID        string `json:"profile_id"`
		BlastID          string `json:"blast_id"`
		ExpectedRevision int64  `json:"expected_revision"`
		Body             string `json:"body"`
		RequestID        string `json:"request_id"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	body := strings.TrimSpace(in.Body)
	if body == "" || len([]rune(body)) > mcpMessageMax {
		return nil, mcpToolFailure("mux__blast_send", tb.ErrInvalidArgument, "body_length", map[string]any{"limit": mcpMessageMax})
	}
	id, err := parseID(in.BlastID, "Blast")
	if err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	group, err := c.readBlastGroup(id)
	if err != nil || group == nil {
		return nil, mcpToolFailure("mux__blast_send", tb.ErrNotFound, "no_such_blast", nil)
	}
	if group.ProfileID != "" && call.Profile != store.EverythingProfile && group.ProfileID != call.Profile {
		return nil, mcpToolFailure("mux__blast_send", tb.ErrNotFound, "no_such_blast", nil)
	}
	if group.Revision != in.ExpectedRevision {
		return nil, mcpToolFailure("mux__blast_send", tb.ErrStaleReview, "blast_revision_mismatch", nil)
	}
	rows, lanes, err := c.blastMemberRows(group, nil, nil)
	if err != nil {
		return nil, mcpToolFailure("mux__blast_send", tb.ErrTemporarilyUnavailable, "blasts_are_unavailable", nil)
	}
	pv := &blastPreview{broadcastPreview: broadcastPreview{Recipients: rows, Warnings: []string{}}, AvailableTokens: []string{}}
	if err := c.resolveBlastTexts(body, rows, lanes, pv); err != nil {
		return nil, mcpToolFailure("mux__blast_send", tb.ErrInvalidArgument, "message_cannot_be_used_for", nil)
	}
	summarizeBroadcastPreview(&pv.broadcastPreview)
	d := &blastSendDetail{Action: "send_blast", BlastID: idStr(group.ID), Blast: group.Name, Revision: group.Revision,
		Body: body, Warnings: pv.Warnings, Seconds: pv.EstimatedSeconds}
	for i, row := range rows {
		lane := lanes[i]
		if !row.Eligible || lane == nil {
			return nil, mcpToolFailure("mux__blast_send", tb.ErrUnsupported, "recipient_cannot_receive", nil)
		}
		// Every destination must be inside the client's grant, or the proposal would reach beyond it.
		rec := blastSendRecipient{Name: row.Name, Network: lane.Network, AccountID: lane.FrozenAccountID, Text: row.Text}
		if lane.AddressRoute == "" {
			cv, err := c.reads.GetConversation(ctx, lane.ConversationID)
			if err != nil || cv == nil || !s.route(cv) {
				return nil, mcpToolFailure("mux__blast_send", tb.ErrUnsupported, "inaccessible_blast_recipients", nil)
			}
			rec.ChatID, rec.AccountID = idStr(cv.ID), cv.AccountID
		} else if lane.FrozenAccountID == "" || !call.AccountAllowed(lane.Network, lane.FrozenAccountID) {
			return nil, mcpToolFailure("mux__blast_send", tb.ErrUnsupported, "inaccessible_blast_recipients", nil)
		}
		d.Recipients = append(d.Recipients, rec)
	}
	if len(d.Recipients) == 0 {
		return nil, mcpToolFailure("mux__blast_send", tb.ErrUnsupported, "blast_has_no_members", nil)
	}
	return d, nil
}

// ---- reviewed Blast audience changes ----

type blastSaveDetail struct {
	Action   string   `json:"action"`
	BlastID  string   `json:"blast_id,omitempty"`
	Name     string   `json:"name"`
	Revision int64    `json:"revision,omitempty"`
	ChatIDs  []string `json:"chat_ids"`
	Chats    []string `json:"chats"`
	params   blastGroupParams
}

// mcpSaveBlast runs the composer's save; tests replace it.
func (c *Core) mcpSaveBlast(p blastGroupParams) (int64, error) {
	c.mcp.mu.Lock()
	f := c.mcp.saveBlast
	c.mcp.mu.Unlock()
	if f != nil {
		return f(p)
	}
	g, err := c.saveBlastGroup(p)
	if err != nil || g == nil {
		return 0, err
	}
	return g.ID, nil
}

func (c *Core) registerMuxBlastSaveTools(b *tb.Broker) {
	blastSavePrompt := prompts.MustTool("mux__blast_save")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.blast_save", Group: tb.GroupLocal, Title: "Save a Blast audience",
		Description: blastSavePrompt.Description,
		Scopes:      []tb.Scope{tb.ScopeBlasts, tb.ScopeBlastsWrite},
		Approval:    tb.ApprovalAlways,
		Input:       blastSavePrompt.Input,
		Prepare: func(ctx context.Context, call *tb.Call) (*tb.Review, error) {
			d, err := c.resolveBlastSave(ctx, call)
			if err != nil {
				return nil, err
			}
			raw, _ := json.Marshal(d)
			summary := mcpToolReview("mux__blast_save", map[string]any{
				"replace": d.BlastID != "", "name": d.Name, "count": len(d.ChatIDs)})
			return &tb.Review{Summary: summary, Detail: raw}, nil
		},
		Execute: func(ctx context.Context, call *tb.Call, _ *tb.Review) (*tb.Result, error) {
			if !call.Approved {
				return nil, mcpToolFailure("mux__blast_save", tb.ErrApprovalRequired, "approval_required", nil)
			}
			d, err := c.resolveBlastSave(ctx, call)
			if err != nil {
				return nil, err
			}
			id, err := c.mcpSaveBlast(d.params)
			if err != nil {
				return nil, mcpToolFailure("mux__blast_save", tb.ErrUnsupported, "blast_was_not_saved", nil)
			}
			r := &tb.Result{}
			return r, mcpToolData(r, "mux__blast_save", "success", map[string]any{"blast_id": idStr(id)})
		},
	})
}

func (c *Core) resolveBlastSave(ctx context.Context, call *tb.Call) (*blastSaveDetail, error) {
	var in struct {
		ProfileID        string   `json:"profile_id"`
		Name             string   `json:"name"`
		Routes           []string `json:"audience_route_refs"`
		BlastID          string   `json:"blast_id"`
		ExpectedRevision int64    `json:"expected_revision"`
		RequestID        string   `json:"request_id"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 100 || len(in.Routes) == 0 || len(in.Routes) > 100 {
		return nil, mcpToolFailure("mux__blast_save", tb.ErrInvalidArgument, "blast_needs_a_name_and", nil)
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	d := &blastSaveDetail{Action: "save_blast", Name: name, ChatIDs: []string{}, Chats: []string{}}
	d.params = blastGroupParams{Name: name}
	if call.Profile != store.EverythingProfile {
		d.params.ProfileID = call.Profile
	}
	if in.BlastID != "" {
		id, err := parseID(in.BlastID, "Blast")
		if err != nil {
			return nil, err
		}
		group, err := c.readBlastGroup(id)
		if err != nil || group == nil {
			return nil, mcpToolFailure("mux__blast_save", tb.ErrNotFound, "no_such_blast", nil)
		}
		if group.ProfileID != "" && call.Profile != store.EverythingProfile && group.ProfileID != call.Profile {
			return nil, mcpToolFailure("mux__blast_save", tb.ErrNotFound, "no_such_blast", nil)
		}
		if group.Revision != in.ExpectedRevision {
			return nil, mcpToolFailure("mux__blast_save", tb.ErrStaleReview, "blast_revision_mismatch", nil)
		}
		members, _, err := c.scopedBlastMembers(ctx, s, group)
		if err != nil {
			return nil, err
		}
		if len(members) == 0 {
			return nil, mcpToolFailure("mux__blast_save", tb.ErrNotFound, "no_such_blast", nil)
		}
		if len(members) != len(group.Members) {
			return nil, mcpToolFailure("mux__blast_save", tb.ErrUnsupported, "inaccessible_existing_audience", nil)
		}
		d.BlastID, d.Revision = idStr(group.ID), group.Revision
		d.params.ID = group.ID
		d.params.ProfileID = group.ProfileID
	}
	seen := map[int64]bool{}
	for _, ref := range in.Routes {
		chat, ok := strings.CutPrefix(ref, "chat:")
		if !ok {
			return nil, mcpToolFailure("mux__blast_save", tb.ErrInvalidArgument, "invalid_audience_route_reference", nil)
		}
		id, err := parseID(chat, "chat")
		if err != nil {
			return nil, err
		}
		cv, err := c.reads.GetConversation(ctx, id)
		if err != nil || cv == nil || !s.route(cv) {
			return nil, mcpToolFailure("mux__blast_save", tb.ErrNotFound, "no_such_chat", nil)
		}
		if seen[cv.ID] {
			continue
		}
		seen[cv.ID] = true
		convID := cv.ID
		d.ChatIDs = append(d.ChatIDs, idStr(cv.ID))
		d.Chats = append(d.Chats, cv.Title)
		d.params.Members = append(d.params.Members, struct {
			ThreadID       string `json:"thread_id"`
			ConversationID *int64 `json:"conversation_id"`
			RouteID        string `json:"route_id"`
		}{ThreadID: store.ThreadIDOf(cv), ConversationID: &convID})
	}
	return d, nil
}
