package toolbroker

import (
	"encoding/json"
	"fmt"
)

// Group is the user-facing action group a tool belongs to (mux-ai.md "Tools and approvals",
// mcp-server.md "Approval settings"). The user's approval settings choose a Decision per group.
type Group string

const (
	GroupRead     Group = "read"     // search and read chats, mail, People, calendars, stories, Graph
	GroupSend     Group = "send"     // messages, email, Blast sends
	GroupOrganize Group = "organize" // archive, reminders, reactions, own edits, drafts, Blast audiences
	GroupContacts Group = "contacts" // creating, editing and merging contacts
	GroupDelete   Group = "delete"   // deleting messages, drafts, contacts or chats
	GroupCalendar Group = "calendar" // creating and changing events
	GroupPhone    Group = "phone"    // device tools; never reachable by MCP clients
	GroupSettings Group = "settings" // rules and other settings changes
)

// Groups lists every group in display order.
var Groups = []Group{GroupRead, GroupSend, GroupOrganize, GroupContacts, GroupDelete, GroupCalendar, GroupPhone, GroupSettings}

// Valid reports whether g is a known group.
func (g Group) Valid() bool {
	for _, x := range Groups {
		if x == g {
			return true
		}
	}
	return false
}

// Decision is what happens to a group's actions.
type Decision string

const (
	DecisionAllow Decision = "allow" // run without a card
	DecisionAsk   Decision = "ask"   // show an approval card
	DecisionNever Decision = "never" // blocked: hidden from the list and refused
)

// Valid reports whether d is a known decision.
func (d Decision) Valid() bool { return d == DecisionAllow || d == DecisionAsk || d == DecisionNever }

// Policy maps groups to decisions. A missing group takes its default.
type Policy map[Group]Decision

// DefaultDecision is the default for a group. Reading and the mux assistant's phone tools are
// allowed; every other change asks. Phone tools still need the turn's intent, and MCP clients
// never reach them (phone-tools.md "Consent").
func DefaultDecision(g Group) Decision {
	if g == GroupRead || g == GroupPhone {
		return DecisionAllow
	}
	return DecisionAsk
}

// Decide returns the decision for g. An unknown or empty group always asks.
func (p Policy) Decide(g Group) Decision {
	if !g.Valid() {
		return DecisionAsk
	}
	if d, ok := p[g]; ok && d.Valid() {
		return d
	}
	return DefaultDecision(g)
}

// Clone copies the policy.
func (p Policy) Clone() Policy {
	if p == nil {
		return nil
	}
	out := make(Policy, len(p))
	for k, v := range p {
		out[k] = v
	}
	return out
}

// Full returns every group with its effective decision, for settings screens.
func (p Policy) Full() Policy {
	out := Policy{}
	for _, g := range Groups {
		out[g] = p.Decide(g)
	}
	return out
}

// Check rejects unknown groups and decisions.
func (p Policy) Check() error {
	for g, d := range p {
		if !g.Valid() {
			return fmt.Errorf("unknown action group %q", g)
		}
		if !d.Valid() {
			return fmt.Errorf("unknown decision %q", d)
		}
	}
	return nil
}

// UnmarshalJSON accepts a JSON object of group to decision.
func (p *Policy) UnmarshalJSON(b []byte) error {
	var m map[Group]Decision
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*p = m
	return nil
}

// groupFor returns the call's group: the per-call one when the tool names it, else the static one.
func (t *Tool) groupFor(c *Call) Group {
	if t.GroupOf != nil {
		if g := t.GroupOf(c); g != "" {
			return g
		}
	}
	return t.Group
}

// changes reports whether a tool has an effect (it carries Prepare and Execute).
func (t *Tool) changes() bool { return t.Prepare != nil && t.Execute != nil }

// needsCard reports whether a call in group g under decision d shows an approval card.
func (t *Tool) needsCard(g Group, d Decision) bool {
	if d != DecisionAsk {
		return false
	}
	// Device reads the user turned on for the session need no card (phone-tools.md).
	if g == GroupPhone && !t.changes() && t.Approval == ApprovalNone {
		return false
	}
	return true
}
