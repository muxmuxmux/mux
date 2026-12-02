package muxai

import (
	"context"
	"encoding/json"
	"errors"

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
}

// IntentWidener lets the loop admit one unrequested action to the registry's review, so its
// approval card can say the user did not ask for it.
type IntentWidener interface {
	WidenIntent(action string) error
}

// WidenIntent adds one action scope to the broker session's intent.
func (r *BrokerRegistry) WidenIntent(action string) error {
	if action == "" {
		return toolbroker.Errorf(toolbroker.ErrInvalidArgument, "no action")
	}
	for _, s := range r.Intent {
		if string(s) == action {
			return nil
		}
	}
	scopes := append(append([]toolbroker.Scope(nil), r.Intent...), toolbroker.Scope(action))
	if err := r.Broker.SetIntent(r.Principal, scopes); err != nil {
		return err
	}
	r.Intent = scopes
	return nil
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
}

func (r *BrokerRegistry) List(ctx context.Context, _ Principal) ([]ToolDescriptor, error) {
	ds, err := r.Broker.List(ctx, r.Principal)
	if err != nil {
		return nil, err
	}
	out := make([]ToolDescriptor, 0, len(ds))
	for _, d := range ds {
		td := ToolDescriptor{Name: d.Name, Description: d.Description, Schema: d.InputSchema,
			Class: ClassRead, Device: d.Registry == toolbroker.RegistryPhone}
		for _, s := range d.Scopes {
			if !isReadScope(s) {
				td.Action = string(s)
			}
		}
		if d.NeedsApproval {
			td.Class = ClassWrite
			if td.Action == string(toolbroker.ScopeDraftsWrite) {
				td.Class = ClassDraft
			}
			if td.Action == "" && td.Device {
				td.Action = "device." + d.Name
			}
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
	ref := ""
	if a != nil {
		ref = a.ID
	}
	res := r.Broker.Invoke(ctx, r.Principal, name, args, ref)
	return convertResult(res), nil
}

func convertResult(res *toolbroker.Result) ToolResult {
	if res == nil {
		return ToolResult{ErrorClass: string(toolbroker.ErrInternal)}
	}
	if res.Error != nil {
		return ToolResult{ErrorClass: string(res.Error.Class)}
	}
	b, _ := json.Marshal(struct {
		Data       json.RawMessage     `json:"data,omitempty"`
		Records    []toolbroker.Record `json:"records,omitempty"`
		NextCursor string              `json:"next_cursor,omitempty"`
		Truncated  bool                `json:"truncated,omitempty"`
	}{res.Data, res.Records, res.NextCursor, res.Truncated})
	return ToolResult{Data: b}
}

func (r *BrokerRegistry) Propose(ctx context.Context, _ Principal, name string, args json.RawMessage) (Proposal, error) {
	res := r.Broker.Invoke(ctx, r.Principal, name, args, "")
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
	return Proposal{ID: p.ID, Summary: p.Review.Summary, Detail: p.Review.Detail}, nil
}

func (r *BrokerRegistry) Approve(id string) (string, error) { return r.Broker.Approve(id) }
func (r *BrokerRegistry) Decline(id string) error           { return r.Broker.Decline(id) }
