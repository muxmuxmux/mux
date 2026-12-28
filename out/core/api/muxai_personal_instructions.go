package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"most/core/muxai"
	"most/core/prompts"
	"most/core/store"
	"most/core/toolbroker"
)

const muxAIInstructionWrite toolbroker.Scope = "assistant_instructions.write"

type instructionInput struct {
	source string
	text   string
}

func matchingPersonalInstructions(rows []store.PersonalInstruction, inputs []instructionInput) ([]string, []store.PersonalInstructionEvaluation) {
	var output []string
	var evaluations []store.PersonalInstructionEvaluation
	for _, row := range rows {
		if !row.Enabled {
			continue
		}
		phrase := strings.ToLower(row.Contains)
		if row.Source == "" && phrase == "" {
			output = append(output, row.Text)
			continue
		}
		var eligible, matched bool
		for _, input := range inputs {
			if row.Source != "" && row.Source != input.source {
				continue
			}
			eligible = true
			if phrase == "" || strings.Contains(strings.ToLower(input.text), phrase) {
				matched = true
				break
			}
		}
		if eligible {
			evaluations = append(evaluations, store.PersonalInstructionEvaluation{ID: row.ID, Revision: row.Revision, Matched: matched})
		}
		if matched {
			output = append(output, row.Text)
		}
	}
	return output, evaluations
}

func (c *Core) bindPersonalInstructions(turn *muxai.Turn, inputs []instructionInput) {
	prior := turn.ContextItems
	turn.ContextItems = func(ctx context.Context) ([]muxai.Item, error) {
		var items []muxai.Item
		var err error
		if prior != nil {
			items, err = prior(ctx)
			if err != nil {
				return nil, err
			}
		}
		profile := turn.Principal.Profile
		if c.receiptPolicy().Incognito || c.checkCompareProfile(ctx, profile) != nil {
			return items, nil
		}
		rows, observations, err := c.reads.PersonalInstructionsWithFreshness(ctx, profile)
		if err != nil {
			return nil, err
		}
		selected, evaluations := matchingPersonalInstructions(rows, inputs)
		if c.receiptPolicy().Incognito || c.checkCompareProfile(ctx, profile) != nil {
			return items, nil
		}
		now := c.now().UnixMilli()
		for _, evaluation := range evaluations {
			current := observations[evaluation.ID]
			if current.WithEvaluation(now, evaluation.Matched) == current {
				continue
			}
			changed, _ := c.Store.RecordPersonalInstructionEvaluations(ctx, profile, now, evaluations)
			if changed {
				c.publish(map[string]any{"type": "muxai.freshness.changed", "profile_id": profile})
			}
			break
		}
		if len(selected) == 0 || c.receiptPolicy().Incognito || c.checkCompareProfile(ctx, profile) != nil {
			return items, nil
		}
		raw, err := json.Marshal(selected)
		if err != nil {
			return nil, err
		}
		item := muxai.Item{ID: turn.Principal.TurnID + "_preferences", Kind: muxai.KindPersonalInstructions,
			Trust: muxai.TrustQuotedData, Result: raw}
		return append(items, item), nil
	}
}

type personalInstructionParams struct {
	Profile string `json:"profile_id"`
	store.PersonalInstructionEdit
}

func (c *Core) handleMuxAIInstructions(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	params, err := parse[personalInstructionParams](raw)
	if err != nil {
		return nil, err
	}
	if params.Profile == "" {
		return nil, store.ErrPersonalInstructionProfile
	}
	if err := c.checkCompareProfile(ctx, params.Profile); err != nil {
		return nil, err
	}
	if method == "muxai.instructions.list" {
		items, err := c.reads.PersonalInstructions(ctx, params.Profile)
		if err != nil {
			return nil, err
		}
		return items, c.checkCompareProfile(ctx, params.Profile)
	}
	return c.editMuxAIInstruction(ctx, params.Profile, params.PersonalInstructionEdit, method == "muxai.instructions.delete")
}

func (c *Core) editMuxAIInstruction(ctx context.Context, profile string, edit store.PersonalInstructionEdit, remove bool) (store.PersonalInstruction, error) {
	row, err := c.Store.EditPersonalInstruction(ctx, profile, edit, remove)
	if err == nil && (remove || row.Revision != edit.Revision) {
		c.publish(map[string]any{"type": "muxai.instructions.changed", "profile_id": profile})
	}
	return row, err
}

func personalInstructionIntent(text string) (edit, remove bool) {
	text = strings.ToLower(strings.TrimSpace(text))
	text = strings.TrimPrefix(text, "please ")
	if strings.HasPrefix(text, "remember to ") || strings.HasPrefix(text, "remember that ") || strings.HasPrefix(text, "from now on, ") {
		return true, false
	}
	if !strings.Contains(text, "instruction") {
		return false, false
	}
	verb, _, _ := strings.Cut(text, " ")
	switch verb {
	case "add", "create", "save", "set", "edit", "change", "update", "enable", "disable":
		return true, false
	case "delete", "remove", "forget":
		return false, true
	default:
		return false, false
	}
}

func (c *Core) instructionToolAccess(ctx context.Context, call *toolbroker.Call) error {
	if call.Source != toolbroker.SourceMuxAI || c.receiptPolicy().Incognito {
		return toolbroker.Errorf(toolbroker.ErrDenied, "personal instructions are unavailable in this call")
	}
	if _, ok := c.muxAITurnText(call.SessionID); !ok {
		return toolbroker.Errorf(toolbroker.ErrDenied, "open Mux AI chat to use personal instructions")
	}
	return c.checkCompareProfile(ctx, call.Profile)
}

func instructionToolError(err error) error {
	switch {
	case errors.Is(err, store.ErrPersonalInstructionMissing):
		return toolbroker.Errorf(toolbroker.ErrNotFound, "%s", err)
	case errors.Is(err, store.ErrPersonalInstructionStale), errors.Is(err, store.ErrPersonalInstructionProfile):
		return toolbroker.Errorf(toolbroker.ErrStaleReview, "%s", err)
	case errors.Is(err, store.ErrPersonalInstructionInvalid):
		return toolbroker.Errorf(toolbroker.ErrInvalidArgument, "%s", err)
	default:
		return toolbroker.Errorf(toolbroker.ErrTemporarilyUnavailable, "personal instructions are unavailable")
	}
}

func (c *Core) prepareInstructionTool(ctx context.Context, call *toolbroker.Call, remove bool) (personalInstructionParams, *toolbroker.Review, error) {
	var params personalInstructionParams
	if err := c.instructionToolAccess(ctx, call); err != nil {
		return params, nil, err
	}
	text, _ := c.muxAITurnText(call.SessionID)
	editIntent, removeIntent := personalInstructionIntent(text)
	if remove && !removeIntent || !remove && !editIntent {
		return params, nil, toolbroker.Errorf(toolbroker.ErrDenied, "the current user request must explicitly ask for this instruction change")
	}
	if err := call.Decode(&params); err != nil {
		return params, nil, err
	}
	row, err := c.reads.PreviewPersonalInstruction(ctx, call.Profile, params.PersonalInstructionEdit, remove)
	if err != nil {
		return params, nil, instructionToolError(err)
	}
	data, err := json.Marshal(row)
	if err != nil {
		return params, nil, err
	}
	summary := "Save personal instruction"
	if remove {
		summary = "Delete personal instruction"
	}
	return params, &toolbroker.Review{Summary: summary, Detail: data, Binding: string(data)}, nil
}

func (c *Core) registerMuxAIInstructionTools() {
	b := c.muxAIBroker()
	register := func(name string, tool toolbroker.Tool) {
		prompt := prompts.MustTool("mux__" + name)
		tool.Name, tool.Description, tool.Input = "mux."+name, prompt.Description, prompt.Input
		tool.Interactive = true
		b.MustRegister(toolbroker.RegistryMux, tool)
	}
	register("list_personal_instructions", toolbroker.Tool{Group: toolbroker.GroupRead,
		Annotations: toolbroker.Annotations{ReadOnly: true},
		Run: func(ctx context.Context, call *toolbroker.Call) (*toolbroker.Result, error) {
			if err := c.instructionToolAccess(ctx, call); err != nil {
				return nil, err
			}
			var params struct {
				Profile string `json:"profile_id"`
			}
			if err := call.Decode(&params); err != nil {
				return nil, err
			}
			rows, err := c.reads.PersonalInstructions(ctx, call.Profile)
			if err != nil {
				return nil, instructionToolError(err)
			}
			if err := c.instructionToolAccess(ctx, call); err != nil {
				return nil, err
			}
			return matterResult(rows)
		}})
	for _, spec := range []struct {
		name   string
		remove bool
	}{{"save_personal_instruction", false}, {"delete_personal_instruction", true}} {
		register(spec.name, toolbroker.Tool{Group: toolbroker.GroupSettings, Approval: toolbroker.ApprovalAlways, AlwaysCard: true,
			Scopes: []toolbroker.Scope{muxAIInstructionWrite}, CardReason: "Review the exact personal instruction change.",
			Prepare: func(ctx context.Context, call *toolbroker.Call) (*toolbroker.Review, error) {
				_, review, err := c.prepareInstructionTool(ctx, call, spec.remove)
				return review, err
			},
			Execute: func(ctx context.Context, call *toolbroker.Call, approved *toolbroker.Review) (*toolbroker.Result, error) {
				params, review, err := c.prepareInstructionTool(ctx, call, spec.remove)
				if err != nil {
					return nil, err
				}
				if review.Binding != approved.Binding {
					return nil, toolbroker.Errorf(toolbroker.ErrStaleReview, "personal instruction changed")
				}
				row, err := c.editMuxAIInstruction(ctx, call.Profile, params.PersonalInstructionEdit, spec.remove)
				if err != nil {
					return nil, instructionToolError(err)
				}
				return matterResult(map[string]any{"id": row.ID, "revision": row.Revision, "deleted": spec.remove})
			},
		})
	}
}
