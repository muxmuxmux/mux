package api

import (
	"context"

	"most/core/graph"
	"most/core/prompts"
	tb "most/core/toolbroker"
)

// Graph reads for MCP (mcp-server.md "Tool catalog"). Graph's connections combine evidence from
// every account, so they are offered only to a client granted all accounts. Evidence, exact
// addresses, map positions and provenance are never returned.

func (c *Core) registerMuxGraphReadTools(b *tb.Broker) {
	getGraphStatePrompt := prompts.MustTool("mux__get_graph_state")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.get_graph_state", Group: tb.GroupRead, Title: "Get Graph state", Scopes: []tb.Scope{tb.ScopeGraph}, Annotations: readOnly,
		Description: getGraphStatePrompt.Description,
		Input:       getGraphStatePrompt.Input,
		Run:         c.mcpGraphState,
	})
	queryGraphPrompt := prompts.MustTool("mux__query_graph")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.query_graph", Group: tb.GroupRead, Title: "Query Graph", Scopes: []tb.Scope{tb.ScopeGraph, tb.ScopePeople}, Annotations: readOnly,
		Description: queryGraphPrompt.Description,
		Input:       queryGraphPrompt.Input,
		Run:         c.mcpQueryGraph,
	})
}

func (c *Core) mcpGraphViews(call *tb.Call) []string {
	if call.Grant.AllAccounts && len(call.Grant.Networks) == 0 && call.Grant.HasScope(tb.ScopePeople) {
		return []string{"connections"}
	}
	return []string{}
}

func (c *Core) mcpGraphState(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	if err := call.Decode(&struct {
		ProfileID string `json:"profile_id"`
	}{}); err != nil {
		return nil, err
	}
	state := graph.StateOff
	if c.graph != nil {
		state = c.graph.State()
	}
	views := c.mcpGraphViews(call)
	if state != graph.StateOn {
		views = []string{}
	}
	r := &tb.Result{}
	return r, mcpToolData(r, "mux__get_graph_state", "success", map[string]any{"state": state, "views": views})
}

func (c *Core) mcpQueryGraph(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID string `json:"profile_id"`
		View      string `json:"view"`
		PersonID  string `json:"person_id"`
		tb.Page
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	if in.View != "connections" {
		return nil, mcpToolFailure("mux__query_graph", tb.ErrInvalidArgument, "view_must_be_connections", nil)
	}
	if len(c.mcpGraphViews(call)) == 0 {
		return nil, mcpToolFailure("mux__query_graph", tb.ErrUnsupported, "full_account_grant_required", nil)
	}
	if c.graph == nil || !c.graph.On() {
		return nil, mcpToolFailure("mux__query_graph", tb.ErrUnsupported, "graph_is_off", nil)
	}
	id, err := parseID(in.PersonID, "person")
	if err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	if convs, err := c.personScope(ctx, s, id, nil); err != nil || len(convs) == 0 {
		return nil, mcpToolFailure("mux__query_graph", tb.ErrNotFound, "no_such_person", nil)
	}
	start := 0
	if in.Cursor != "" {
		if err := call.OpenCursor(in.Cursor, &start); err != nil {
			return nil, err
		}
	}
	cs, err := c.graphProfileConnections(call.Profile, id, -1)
	if err != nil {
		return nil, mcpToolFailure("mux__query_graph", tb.ErrTemporarilyUnavailable, "graph_is_unavailable", nil)
	}
	type link struct {
		PersonID string   `json:"person_id"`
		Strength float64  `json:"strength"`
		Kinds    []string `json:"kinds"`
	}
	r := &tb.Result{}
	out := []link{}
	for i, cn := range cs {
		if i < start {
			continue
		}
		if convs, err := c.personScope(ctx, s, cn.Person.ID, nil); err != nil || len(convs) == 0 {
			continue
		}
		if len(out) == in.Size() {
			if r.NextCursor, err = call.SealCursor(i); err != nil {
				return nil, err
			}
			break
		}
		kinds := make([]string, 0, len(cn.Kinds))
		for _, k := range cn.Kinds {
			kinds = append(kinds, k.Kind)
		}
		out = append(out, link{PersonID: idStr(cn.Person.ID), Strength: cn.Weight, Kinds: kinds})
		r.Records = append(r.Records, tb.Record{Trust: tb.TrustUntrusted, Kind: "person", ProfileID: call.Profile,
			ItemID: idStr(cn.Person.ID), Sender: &tb.Sender{Name: cn.Person.Name}})
	}
	return r, mcpToolData(r, "mux__query_graph", "success", map[string]any{"connections": out, "person_id": idStr(id)})
}
