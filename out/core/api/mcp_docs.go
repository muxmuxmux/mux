package api

import (
	"context"
	"encoding/json"
	"strings"

	"most/core/prompts"
	tb "most/core/toolbroker"
)

// MCPServerInstructions are sent on initialize (mcp-server.md "Server instructions").
var MCPServerInstructions = prompts.MustRender("mcp/client-initialization/request.mustache", nil)

type mcpDoc struct {
	Topic string `json:"topic"`
	Text  string `json:"text"`
}

var mcpDocs = func() []mcpDoc {
	var topics []mcpDoc
	if err := json.Unmarshal([]byte(prompts.MustRender("tools/mux__search_docs/responses/topics.mustache", nil)), &topics); err != nil {
		panic("invalid bundled tool help")
	}
	return topics
}()

func (c *Core) mcpSearchDocs(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		Query string `json:"query"`
		tb.Page
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(in.Query))
	out := []mcpDoc{}
	for _, d := range mcpDocs {
		if q == "" || strings.Contains(strings.ToLower(d.Topic+" "+d.Text), q) {
			out = append(out, d)
		}
	}
	if len(out) > in.Size() {
		out = out[:in.Size()]
	}
	r := &tb.Result{}
	return r, mcpToolData(r, "mux__search_docs", "success", map[string]any{"docs": out, "instructions": MCPServerInstructions})
}
