package api

import (
	"context"

	"most/core/store"
	tb "most/core/toolbroker"
)

// Blast reads for MCP (mcp-server.md "Tool catalog"). A Blast's audience is filtered to the
// client's grant: out-of-scope targets are left out without a count, and reply previews, which
// can come from any member's chat, are never returned.

func (c *Core) registerMuxBlastReadTools(b *tb.Broker) {
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.list_blasts", Title: "List Blasts", Scopes: []tb.Scope{tb.ScopeBlasts}, Annotations: readOnly,
		Description: "Lists saved Blasts (named audiences) that have at least one member inside this client's access, newest activity first.",
		Input:       schema(pProfile+`,`+pPage, "profile_id"),
		Run:         c.mcpListBlasts,
	})
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.get_blast", Title: "Get Blast", Scopes: []tb.Scope{tb.ScopeBlasts}, Annotations: readOnly,
		Description: "Returns a saved Blast's members that are inside this client's access, with their exact routes.",
		Input:       schema(pProfile+`,"blast_id":{"type":"string"}`, "profile_id", "blast_id"),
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
		return nil, nil, tb.Errorf(tb.ErrTemporarilyUnavailable, "Blasts are unavailable")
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
		return nil, tb.Errorf(tb.ErrTemporarilyUnavailable, "Blasts are unavailable")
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
	return r, r.SetData(map[string]any{"blasts": out})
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
		return nil, tb.Errorf(tb.ErrNotFound, "no such Blast")
	}
	members, names, err := c.scopedBlastMembers(ctx, s, group)
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return nil, tb.Errorf(tb.ErrNotFound, "no such Blast")
	}
	r := &tb.Result{Records: []tb.Record{{Trust: tb.TrustUntrusted, Kind: "blast", ProfileID: call.Profile,
		ItemID: idStr(group.ID), Subject: group.Name}}}
	for i, m := range members {
		r.Records = append(r.Records, tb.Record{Trust: tb.TrustUntrusted, Kind: "blast_member", ProfileID: call.Profile,
			NetworkID: m.Network, SourceAccountID: m.AccountID, ConversationID: m.ChatID, ItemID: m.PersonID,
			Sender: &tb.Sender{Name: names[i]}})
	}
	return r, r.SetData(map[string]any{"blast_id": idStr(group.ID), "members": members})
}
