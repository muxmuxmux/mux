package api

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"most/core/networks"
	tb "most/core/toolbroker"
)

// The user's approval settings for the mux assistant (mux-ai.md "Approval settings"). MCP clients keep their
// own per client (mcp-server.md "Approval settings").

const assistantPolicyKey = "approval_policy:assistant"

// AssistantApprovalPolicy returns the mux assistant's approval settings; unset groups take the defaults.
func (c *Core) AssistantApprovalPolicy() tb.Policy {
	raw, err := c.reads.Meta(c.ctx, assistantPolicyKey)
	if err != nil || raw == "" {
		return tb.Policy{}
	}
	var p tb.Policy
	if json.Unmarshal([]byte(raw), &p) != nil {
		return tb.Policy{}
	}
	// One unknown entry, such as a group from another version, must not reset the user's other
	// choices to their defaults: only that entry is dropped.
	for g, d := range p {
		if !g.Valid() || !d.Valid() {
			delete(p, g)
		}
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
		return map[string]any{"policy": c.AssistantApprovalPolicy().Full(), "groups": tb.Groups,
			"ban_risk_allowed": c.AssistantAllowsBanRiskNetworks(), "exceptions": approvalExceptions}, true, nil
	case "approval.policy.ban_risk":
		p, err := parse[struct {
			Allowed bool `json:"allowed"`
		}](params)
		if err != nil {
			return nil, true, err
		}
		v := "off"
		if p.Allowed {
			v = "on"
		}
		if err := c.Store.SetMeta(c.ctx, assistantBanRiskKey, v); err != nil {
			return nil, true, err
		}
		c.publish(map[string]any{"type": "approval.policy.changed", "policy": c.AssistantApprovalPolicy().Full(),
			"ban_risk_allowed": p.Allowed})
		return map[string]any{"ban_risk_allowed": p.Allowed}, true, nil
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

// assistantBanRiskKey holds the opt-in "Also allow without asking on networks that ban automation"
// (mux-ai.md "Tools and approvals"). Off unless set to "on".
const assistantBanRiskKey = "approval_ban_risk:assistant"

// AssistantAllowsBanRiskNetworks reports the opt-in. Interactive mux assistant turns then skip the
// network rule of autoBlock; Incognito, AlwaysCard tools, MCP clients and background turns keep theirs.
func (c *Core) AssistantAllowsBanRiskNetworks() bool {
	v, err := c.reads.Meta(c.ctx, assistantBanRiskKey)
	return err == nil && v == "on"
}

// approvalExceptions is what still asks under Allow, for the Approvals settings to list.
var approvalExceptions = []map[string]string{
	{"id": "ban_risk_networks", "title": "Networks that ban automation",
		"detail": "Discord, X, LINE, Google Chat, WhatsApp, Messenger, Instagram, LinkedIn, Slack and Reddit can restrict or ban accounts they find automated, so sends, reactions, edits and deletes there ask."},
	{"id": "incognito", "title": "Incognito chats", "detail": "Sends and deletes in a chat in Incognito always ask."},
	{"id": "feedback", "title": "Feedback reports", "detail": "A feedback report can hold private details, so it always asks."},
}

// noAutomationNetworks forbid automated activity outside broadcasts' own rules: Meta's human-like
// use, and LinkedIn, Slack and Reddit's terms (safety.md "Risks").
var noAutomationNetworks = map[string]bool{"whatsapp": true, "messenger": true, "instagram": true,
	"facebook": true, "linkedin": true, "slack": true, "reddit": true}

// backgroundSendNetworks may take a send from a background turn without a tap (mux-ai.md
// "Background turns"); email networks join them through isEmailNetwork.
var backgroundSendNetworks = map[string]bool{"gmessages": true, "signal": true, "telegram": true,
	"whatsapp": true, "messenger": true}

func backgroundSendable(network string) bool {
	return backgroundSendNetworks[network] || isEmailNetwork(network)
}

// BackgroundApprovalPolicy is the policy for the mux assistant's background turns (scheduled
// follow-ups and reply rules): the user's assistant settings, except that Send is allowed whatever
// the interactive Send setting says and Delete always asks. autoBlock still limits background
// sends to backgroundSendNetworks and chats outside Incognito.
func (c *Core) BackgroundApprovalPolicy() tb.Policy {
	p := c.AssistantApprovalPolicy().Clone()
	if p == nil {
		p = tb.Policy{}
	}
	p[tb.GroupSend] = tb.DecisionAllow
	p[tb.GroupDelete] = tb.DecisionAsk
	return p
}

// autoBlockLogged is autoBlock with a content-free log line when an allowed action still asks:
// the source, group, network IDs and the reason's class, never the tool's arguments or chats.
func (c *Core) autoBlockLogged(src tb.Source, group tb.Group, rv *tb.Review) string {
	why := c.autoBlock(src, group, rv)
	if why != "" {
		class := "network"
		switch {
		case strings.Contains(why, "Incognito"):
			class = "incognito"
		case strings.Contains(why, "could not"):
			class = "unchecked"
		case src == tb.SourceMuxAIBackground && group == tb.GroupSend:
			class = "background_network"
		}
		c.log.Info().Str("source", string(src)).Str("group", string(group)).Strs("networks", rv.Networks).
			Str("reason", class).Msg("Approval gate asked under Allow")
	}
	return why
}

// autoBlock keeps the user's tap for actions that safety.md never lets run by themselves, even in
// a group the user set to Allow: sends, reactions, edits and deletes on networks that forbid
// automation, and sends and deletes in a chat that is in Incognito. A background turn may send
// only to backgroundSendNetworks; the broker turns any block there into approval_required.
func (c *Core) autoBlock(src tb.Source, group tb.Group, rv *tb.Review) string {
	if group != tb.GroupSend && group != tb.GroupOrganize && group != tb.GroupDelete {
		return ""
	}
	if src == tb.SourceMuxAIBackground && group == tb.GroupSend {
		if len(rv.Networks) == 0 {
			return "the destination could not be checked"
		}
		for _, n := range rv.Networks {
			if !backgroundSendable(n) {
				return networkTitle(n) + " needs your tap for every send from a background run"
			}
		}
	} else if src != tb.SourceMuxAI || !c.AssistantAllowsBanRiskNetworks() {
		for _, n := range rv.Networks {
			if noAutomationNetworks[n] || networks.BroadcastRefusal(n) != "" {
				what := "automated activity"
				if group == tb.GroupSend {
					what = "automated sends"
				}
				return networkName(n) + " can ban accounts for " + what + ", so mux always asks here"
			}
		}
	}
	if group == tb.GroupOrganize {
		return ""
	}
	// A new email has no chat yet, so there is no Incognito choice to honour; any other background
	// send must name the chats it reaches.
	if src == tb.SourceMuxAIBackground && len(rv.Conversations) == 0 && !allEmail(rv.Networks) {
		return "mux could not check this chat, so it asks"
	}
	for _, id := range rv.Conversations {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return "mux could not check this chat, so it asks"
		}
		conv, err := c.reads.GetConversation(c.ctx, n)
		if err != nil || conv == nil {
			return "mux could not check this chat, so it asks"
		}
		if policy, _ := c.chatPrivacy(conv); policy.Incognito {
			return "Incognito is on for this chat, so mux always asks here"
		}
	}
	return ""
}

func allEmail(ns []string) bool {
	for _, n := range ns {
		if !isEmailNetwork(n) {
			return false
		}
	}
	return len(ns) > 0
}
