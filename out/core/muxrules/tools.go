package muxrules

import (
	"context"
	"errors"

	"most/core/muxai"
	"most/core/prompts"
	"most/core/toolbroker"
)

// ToolProposeRule is the mux assistant tool that turns the user's direct request into a rule proposal.
const ToolProposeRule = "mux.propose_rule"

type proposeArgs struct {
	ProfileID string `json:"profile_id"`
	RequestID string `json:"request_id,omitempty"`
	RuleProposal
}

// RegisterTools registers mux.propose_rule in the mux registry. It needs the rule.create scope in
// the grant and in the turn's verified intent, and always needs the user's approval. Background
// sources never see it, so a background turn cannot create, edit or enable a rule.
func RegisterTools(b *toolbroker.Broker, svc *Service) error {
	prepare := func(ctx context.Context, c *toolbroker.Call) (*Review, error) {
		if c.Source != toolbroker.SourceMuxAI {
			return nil, toolbroker.Errorf(toolbroker.ErrNotFound, "no such tool")
		}
		var in proposeArgs
		if err := c.Decode(&in); err != nil {
			return nil, err
		}
		// Whether the rule may send comes from the user's own message in this turn, never from
		// the proposal (mux-ai.md "Sending from background turns").
		text := ""
		if svc.o.UserText != nil {
			if t, ok := svc.o.UserText(c.SessionID); ok {
				text = t
			}
		}
		in.Spec.BindRequest(text)
		rv, err := svc.ReviewProposal(ctx, c.Profile, in.RuleProposal, c.AccountAllowed)
		if err != nil {
			var ve *ValidationError
			if errors.As(err, &ve) {
				return nil, toolbroker.Errorf(toolbroker.ErrInvalidArgument, "%s", ve.Msg)
			}
			return nil, err
		}
		return &rv, nil
	}
	declaration := prompts.MustTool("mux__propose_rule")
	return b.Register(toolbroker.RegistryMux, toolbroker.Tool{
		Name:  ToolProposeRule,
		Title: "Propose a rule",
		// Creating a rule changes the mux assistant's settings (mux-ai.md "Approval settings").
		Group:       toolbroker.GroupSettings,
		Description: declaration.Description,
		Input:       declaration.Input,
		Scopes:      []toolbroker.Scope{muxai.ScopeRuleCreate},
		Profile:     toolbroker.ProfileRequired,
		Approval:    toolbroker.ApprovalAlways,
		Prepare: func(ctx context.Context, c *toolbroker.Call) (*toolbroker.Review, error) {
			rv, err := prepare(ctx, c)
			if err != nil {
				return nil, err
			}
			return &toolbroker.Review{Summary: rv.Summary, Detail: rv.Detail, ResultClass: "receipt"}, nil
		},
		Execute: func(ctx context.Context, c *toolbroker.Call, _ *toolbroker.Review) (*toolbroker.Result, error) {
			// The broker has just re-prepared and matched the approved digest.
			rv, err := prepare(ctx, c)
			if err != nil {
				return nil, err
			}
			r, err := svc.SaveApproved(ctx, c.Profile, c.SessionID, *rv)
			if errors.Is(err, ErrConflict) {
				return nil, toolbroker.Errorf(toolbroker.ErrStaleReview, "the rule changed since review; propose it again")
			}
			if err != nil {
				return nil, err
			}
			res := &toolbroker.Result{}
			res.Data, _ = prompts.JSON("tools/mux__propose_rule/responses/success.mustache", map[string]any{
				"rule_id": r.ID, "revision": r.Revision, "state": r.State,
			})
			return res, nil
		},
	})
}
