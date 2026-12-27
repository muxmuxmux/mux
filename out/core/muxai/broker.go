package muxai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"most/core/prompts"
	"most/core/toolbroker"
)

// BrokerRegistry adapts the shared tool broker (core/toolbroker) to the loop for one turn. The
// host opens the broker session (SourceMuxAI or SourceMuxAIBackground), records the verified
// intent with SetIntent, and passes the principal here. The broker enforces grants, intent and
// approvals; the loop's own checks run before it as a second line.
type BrokerRegistry struct {
	Broker    *toolbroker.Broker
	Principal toolbroker.Principal
	// Intent is the scope set the host passed to SetIntent for this turn.
	Intent []toolbroker.Scope
	// Profile is the turn's profile. The model never chooses it: tools that take a profile_id get
	// this one, and the argument is left out of the schemas the model sees.
	Profile string
	// Zone is the device's time zone. When set, every record with a time also carries time_local,
	// that instant in RFC 3339 with the local offset, so the model never reads bare UTC.
	Zone     func() *time.Location
	profiled map[string]bool
}

// hiddenFromMuxAI are tools that only cost the mux assistant steps: the profile is the turn's own, and the
// tool docs are already in its instructions.
var hiddenFromMuxAI = map[string]bool{
	"mux.list_profiles": true, "mux.search_docs": true,
	"mux.get_followups": true, "mux.search_followups": true, "mux.update_followup": true,
}

// withoutProfile removes profile_id from an object schema's properties and required list.
func withoutProfile(schema json.RawMessage) (json.RawMessage, bool) {
	var m map[string]any
	if json.Unmarshal(schema, &m) != nil {
		return schema, false
	}
	props, _ := m["properties"].(map[string]any)
	if _, ok := props["profile_id"]; !ok {
		return schema, false
	}
	delete(props, "profile_id")
	if req, ok := m["required"].([]any); ok {
		var keep []any
		for _, r := range req {
			if r != "profile_id" {
				keep = append(keep, r)
			}
		}
		if len(keep) == 0 {
			delete(m, "required")
		} else {
			m["required"] = keep
		}
	}
	out, _ := json.Marshal(m)
	return out, true
}

// toolArgumentsObject also accepts omitted arguments for no-argument tools.
func toolArgumentsObject(args json.RawMessage) bool {
	if len(args) == 0 {
		return true
	}
	value := bytes.TrimLeft(args, " \t\r\n")
	return len(value) > 0 && value[0] == '{' && json.Valid(args)
}

// withProfile sets profile_id on a valid argument object.
func (r *BrokerRegistry) withProfile(name string, args json.RawMessage) (json.RawMessage, *toolbroker.Error) {
	if !toolArgumentsObject(args) {
		return nil, toolbroker.Errorf(toolbroker.ErrInvalidArgument, "tool arguments must be a JSON object")
	}
	if !r.profiled[name] || r.Profile == "" {
		return args, nil
	}
	fields := make(map[string]json.RawMessage)
	if len(args) > 0 {
		if err := json.Unmarshal(args, &fields); err != nil {
			return nil, toolbroker.Errorf(toolbroker.ErrInvalidArgument, "tool arguments must be a JSON object")
		}
	}
	fields["profile_id"], _ = json.Marshal(r.Profile)
	out, err := json.Marshal(fields)
	if err != nil {
		return nil, toolbroker.Errorf(toolbroker.ErrInvalidArgument, "tool arguments must be a JSON object")
	}
	return out, nil
}

// Proposer is implemented by registries whose approval tools create a reviewable proposal
// before the user decides. Approve and Decline are host-only: Turn.Resume is called only from
// the user's tap on the approval card.
type Proposer interface {
	Propose(ctx context.Context, p Principal, name string, args json.RawMessage) (Proposal, error)
	Approve(proposalID string) (ref string, err error)
	Decline(proposalID string) error
}

// Proposal is what the approval card renders: host-written summary and the exact structured
// destination, account and content.
type Proposal struct {
	ID      string          `json:"id"`
	Summary string          `json:"summary"`
	Detail  json.RawMessage `json:"detail,omitempty"`
	// Group is the action group, for the card's "Always allow" (mux-ai.md "Approval settings").
	Group string `json:"group,omitempty"`
	// AlwaysCard: the card always shows and offers no Always allow.
	AlwaysCard bool `json:"always_card,omitempty"`
	// Reason says why this card shows although its group is allowed (mux-ai.md "Tools and approvals").
	Reason string `json:"reason,omitempty"`
}

func (r *BrokerRegistry) List(ctx context.Context, p Principal) ([]ToolDescriptor, error) {
	ds, err := r.Broker.List(ctx, r.Principal)
	if err != nil {
		return nil, err
	}
	out := make([]ToolDescriptor, 0, len(ds))
	r.profiled = map[string]bool{}
	for _, d := range ds {
		if hiddenFromMuxAI[d.Name] {
			continue
		}
		td := ToolDescriptor{Name: d.Name, Description: d.Description, Schema: d.InputSchema,
			Class: ClassRead, Device: d.Registry == toolbroker.RegistryPhone}
		td.approvalFromCall = true
		if s, had := withoutProfile(d.InputSchema); had && r.Profile != "" {
			td.Schema, r.profiled[d.Name] = s, true
		}
		for _, s := range d.Scopes {
			if !isReadScope(s) {
				td.Action = string(s)
			}
		}
		// A change in a group the user allowed is still a write for the intent check, but runs
		// without a card. Device tools keep their own consent path.
		allowedChange := !d.PolicyBlocked && !d.NeedsApproval && !td.Device && d.Group != "" && d.Group != toolbroker.GroupRead
		if d.NeedsApproval || d.PolicyBlocked || allowedChange {
			td.AutoApproved = allowedChange
			td.Class = ClassWrite
			if td.Action == "" && !td.Device {
				// Tools whose action scope comes from the call's arguments
				// (chat_action, message_action) belong to the chat family.
				td.Action = IntentChat
			}
			if td.Action == string(toolbroker.ScopeDraftsWrite) {
				td.Class = ClassDraft
			}
			if td.Action == "" && td.Device {
				td.Action = "device." + d.Name
			}
		}
		switch d.Name {
		case "mux.save_draft":
			if !p.Background {
				td.Action = string(ScopeAssistantDraftSave)
			}
		case "mux.delete_draft":
			td.Action = string(ScopeAssistantDraftDelete)
		}
		out = append(out, td)
	}
	return out, nil
}

func isReadScope(s toolbroker.Scope) bool {
	if s == toolbroker.ScopeDiscovery {
		return true
	}
	for _, r := range toolbroker.ReadScopes {
		if r == s {
			return true
		}
	}
	return false
}

func (r *BrokerRegistry) Invoke(ctx context.Context, _ Principal, name string, args json.RawMessage, a *ApprovalRef) (ToolResult, error) {
	args, argErr := r.withProfile(name, args)
	if argErr != nil {
		return r.convert(&toolbroker.Result{Error: argErr}), nil
	}
	ref := ""
	if a != nil {
		ref = a.ID
	}
	if ref != "" {
		return r.convert(r.Broker.Invoke(ctx, r.Principal, name, args, ref)), nil
	}
	// The loop shows its own cards, so it never waits inside the broker. An allowed action that the
	// safety gate still sends to a card comes back as a proposal, and the loop shows its card.
	res := r.Broker.Propose(ctx, r.Principal, name, args)
	if res != nil && res.Proposal != nil {
		pend := &Proposal{ID: res.Proposal.ID, Summary: res.Proposal.Summary, Group: string(res.Proposal.Group)}
		if p, ok := r.Broker.Proposal(res.Proposal.ID); ok {
			pend.Detail, pend.Group, pend.AlwaysCard, pend.Reason = p.Review.Detail, string(cardGroup(p)), p.AlwaysCard, p.Reason
		}
		return ToolResult{Pending: pend}, nil
	}
	return r.convert(res), nil
}

func (r *BrokerRegistry) convert(res *toolbroker.Result) ToolResult {
	var loc *time.Location
	if r.Zone != nil {
		loc = r.Zone()
	}
	return convertResultIn(res, loc)
}

// localRecord is a record as the model sees it, with its time in the device's zone.
type localRecord struct {
	toolbroker.Record
	TimeLocal string `json:"time_local,omitempty"`
}

func localRecords(recs []toolbroker.Record, loc *time.Location) any {
	switch {
	case len(recs) == 0:
		return nil
	case loc == nil:
		return recs
	}
	out := make([]localRecord, len(recs))
	for i, rec := range recs {
		out[i].Record = rec
		if rec.Time > 0 {
			out[i].TimeLocal = time.UnixMilli(rec.Time).In(loc).Format(time.RFC3339)
		}
	}
	return out
}

func convertResult(res *toolbroker.Result) ToolResult { return convertResultIn(res, nil) }

func convertResultIn(res *toolbroker.Result, loc *time.Location) ToolResult {
	if res == nil {
		return ToolResult{ErrorClass: string(toolbroker.ErrInternal)}
	}
	if res.Error != nil {
		return ToolResult{ErrorClass: string(res.Error.Class), ErrorMessage: res.Error.Message,
			MissingIntent: res.Error.MissingIntent, PolicyBlocked: res.Error.PolicyBlocked}
	}
	restricted := res.Sensitive
	values := make(map[string]any, 4)
	if len(res.Data) != 0 {
		values["data"] = res.Data
	}
	if records := localRecords(res.Records, loc); records != nil {
		if len(values) != 0 {
			values["comma_before_records"] = true
		}
		values["records"] = records
	}
	if res.NextCursor != "" {
		if len(values) != 0 {
			values["comma_before_cursor"] = true
		}
		values["next_cursor"] = res.NextCursor
	}
	if res.Truncated {
		if len(values) != 0 {
			values["comma_before_truncated"] = true
		}
		values["truncated"] = true
	}
	b, _ := prompts.JSON("tool-runtime/responses/broker-result.mustache", values)
	if restricted {
		// Sensitive device values reach the model for this turn only; history keeps a receipt.
		receipt := prompts.MustJSON("tool-runtime/responses/restricted-receipt.mustache", map[string]any{"tool": res.Tool})
		return ToolResult{Data: b, Restricted: true, Receipt: receipt}
	}
	return ToolResult{Data: b, CalendarEvent: res.CalendarEvent, ReceiptSources: res.ReceiptSources}
}

func (r *BrokerRegistry) Propose(ctx context.Context, _ Principal, name string, args json.RawMessage) (Proposal, error) {
	args, argErr := r.withProfile(name, args)
	if argErr != nil {
		return Proposal{}, argErr
	}
	res := r.Broker.Propose(ctx, r.Principal, name, args)
	if res.Error != nil {
		return Proposal{}, res.Error
	}
	if res.Proposal == nil {
		return Proposal{}, errors.New("the tool created no proposal")
	}
	p, ok := r.Broker.Proposal(res.Proposal.ID)
	if !ok {
		return Proposal{}, errors.New("the proposal is gone")
	}
	return Proposal{ID: p.ID, Summary: p.Review.Summary, Detail: p.Review.Detail, Group: string(cardGroup(p)), AlwaysCard: p.AlwaysCard, Reason: p.Reason}, nil
}

func (r *BrokerRegistry) Approve(id string) (string, error) { return r.Broker.Approve(id) }
func (r *BrokerRegistry) Decline(id string) error           { return r.Broker.Decline(id) }

// cardGroup is the group the card may offer "Always allow" for: none for an AlwaysCard tool or a
// card the safety gate raised in an allowed group (mux-ai.md "Tools and approvals").
func cardGroup(p *toolbroker.Proposal) toolbroker.Group {
	if p.AlwaysCard || p.Reason != "" {
		return ""
	}
	return p.Group
}
