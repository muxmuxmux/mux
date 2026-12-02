package api

import (
	"encoding/json"
	"errors"
	"strings"

	tb "most/core/toolbroker"
)

// The user's approval settings for Mux AI (mux-ai.md "Approval settings"). MCP clients keep their
// own per client (mcp-server.md "Approval settings").

const assistantPolicyKey = "approval_policy:assistant"

// AssistantApprovalPolicy returns Mux AI's approval settings; unset groups take the defaults.
func (c *Core) AssistantApprovalPolicy() tb.Policy {
	raw, err := c.reads.Meta(c.ctx, assistantPolicyKey)
	if err != nil || raw == "" {
		return tb.Policy{}
	}
	var p tb.Policy
	if json.Unmarshal([]byte(raw), &p) != nil || p.Check() != nil {
		return tb.Policy{}
	}
	return p
}

func (c *Core) setAssistantApprovalPolicy(p tb.Policy) error {
	if err := p.Check(); err != nil {
		return err
	}
	b, _ := json.Marshal(p)
	if err := c.Store.SetMeta(c.ctx, assistantPolicyKey, string(b)); err != nil {
		return err
	}
	c.publish(map[string]any{"type": "approval.policy.changed", "policy": p.Full()})
	return nil
}

// handleApprovalPolicy serves approval.policy.get and approval.policy.set.
func (c *Core) handleApprovalPolicy(method string, params json.RawMessage) (any, bool, error) {
	if !strings.HasPrefix(method, "approval.policy.") {
		return nil, false, nil
	}
	switch method {
	case "approval.policy.get":
		return map[string]any{"policy": c.AssistantApprovalPolicy().Full(), "groups": tb.Groups}, true, nil
	case "approval.policy.set":
		p, err := parse[struct {
			Group    tb.Group    `json:"group"`
			Decision tb.Decision `json:"decision"`
			Policy   tb.Policy   `json:"policy"`
		}](params)
		if err != nil {
			return nil, true, err
		}
		pol := c.AssistantApprovalPolicy().Clone()
		if pol == nil {
			pol = tb.Policy{}
		}
		switch {
		case p.Policy != nil:
			pol = p.Policy
		case p.Group != "":
			pol[p.Group] = p.Decision
		default:
			return nil, true, errors.New("give a group and decision, or a whole policy")
		}
		if err := c.setAssistantApprovalPolicy(pol); err != nil {
			return nil, true, err
		}
		return map[string]any{"policy": pol.Full()}, true, nil
	}
	return nil, true, errors.New("unknown method " + method)
}
