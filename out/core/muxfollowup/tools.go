package muxfollowup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"most/core/muxai"
	"most/core/prompts"
	"most/core/toolbroker"
)

// The mux assistant's follow-up tools (mux-ai.md "Scheduled follow-ups").
const (
	ToolSchedule = "mux.schedule_followup"
	ToolList     = "mux.list_followups"
	ToolEdit     = "mux.edit_followup"
	ToolCancel   = "mux.cancel_followup"
)

// UserTextFunc returns the composer text of the interactive mux turn with this ID; ok is false
// for any other session.
type UserTextFunc func(turnID string) (text string, ok bool)

// RegisterTools exposes read and mutation tools only in foreground assistant sessions.
func RegisterTools(b *toolbroker.Broker, svc *Service, userText UserTextFunc) error {
	listDeclaration := prompts.MustTool("mux__list_followups")
	list := toolbroker.Tool{
		Name: ToolList, Title: "List follow-ups", Group: toolbroker.GroupRead,
		Description: listDeclaration.Description,
		Input:       listDeclaration.Input, Profile: toolbroker.ProfileRequired, Interactive: true,
		Annotations: toolbroker.Annotations{ReadOnly: true},
		Run: func(ctx context.Context, c *toolbroker.Call) (*toolbroker.Result, error) {
			list, err := svc.List(ctx, c.Profile)
			if err != nil {
				return nil, err
			}
			views := make([]View, 0, len(list))
			for _, f := range list {
				views = append(views, ViewOf(f))
			}
			zone, now := svc.NowLocal()
			res := &toolbroker.Result{}
			res.Data, err = prompts.JSON("tools/mux__list_followups/responses/success.mustache", map[string]any{
				"followups": views, "zone": zone, "now_local": now,
			})
			return res, err
		},
	}
	tools := []toolbroker.Tool{list}
	for _, spec := range []struct {
		name, title, wireName string
	}{
		{ToolSchedule, "Schedule a follow-up", "mux__schedule_followup"},
		{ToolEdit, "Change a follow-up", "mux__edit_followup"},
		{ToolCancel, "Cancel a follow-up", "mux__cancel_followup"},
	} {
		declaration := prompts.MustTool(spec.wireName)
		tools = append(tools, toolbroker.Tool{
			Name: spec.name, Title: spec.title, Description: declaration.Description, Input: declaration.Input,
			Group: toolbroker.GroupSettings, Scopes: []toolbroker.Scope{muxai.ScopeScheduledFollowupWrite},
			Profile: toolbroker.ProfileRequired, Interactive: true, Approval: toolbroker.ApprovalAlways, ShowWhenBlocked: true,
			Prepare: func(ctx context.Context, c *toolbroker.Call) (*toolbroker.Review, error) {
				m, err := svc.prepareMutation(ctx, c, userText)
				if err != nil {
					return nil, mutationError(err)
				}
				return m.review(spec.title)
			},
			Execute: func(ctx context.Context, c *toolbroker.Call, reviewed *toolbroker.Review) (*toolbroker.Result, error) {
				if !c.Approved {
					return nil, toolbroker.Errorf(toolbroker.ErrApprovalRequired, "the follow-up change needs approval")
				}
				m, err := svc.prepareMutation(ctx, c, userText)
				if err != nil {
					return nil, mutationError(err)
				}
				current, err := m.review(spec.title)
				if err != nil {
					return nil, err
				}
				if reviewed == nil || reviewed.Binding != current.Binding || !bytes.Equal(reviewed.Detail, current.Detail) {
					return nil, toolbroker.Errorf(toolbroker.ErrStaleReview, "the follow-up changed; list it again")
				}
				f, err := m.apply(ctx, svc)
				if err != nil {
					return nil, mutationError(err)
				}
				v := ViewOf(f)
				res := &toolbroker.Result{}
				res.Data, err = prompts.JSON("tools/"+spec.wireName+"/responses/success.mustache", map[string]any{
					"status": m.status, "followup": v, "stored_instruction": f.Instruction, "when": v.When,
				})
				return res, err
			},
		})
	}
	for _, t := range tools {
		if err := b.Register(toolbroker.RegistryMux, t); err != nil {
			return err
		}
	}
	return nil
}

type followupMutation struct {
	before *Followup
	next   Followup
	status string
	timed  bool
}

func (s *Service) prepareMutation(ctx context.Context, c *toolbroker.Call, userText UserTextFunc) (followupMutation, error) {
	if c.Source != toolbroker.SourceMuxAI {
		return followupMutation{}, toolbroker.Errorf(toolbroker.ErrNotFound, "no such tool")
	}
	text, ok := userText(c.SessionID)
	if !ok {
		return followupMutation{}, toolbroker.Errorf(toolbroker.ErrDenied, "this turn cannot change scheduled follow-ups")
	}
	if c.Tool == ToolSchedule {
		var in struct {
			ProfileID string `json:"profile_id"`
			RequestID string `json:"request_id"`
			Request
		}
		if err := c.Decode(&in); err != nil {
			return followupMutation{}, err
		}
		f, err := s.prepareCreate(c.Profile, c.SessionID, text, in.Request, c.SessionStartedAt)
		return followupMutation{next: f, status: "scheduled", timed: true}, err
	}
	var in struct {
		ProfileID   string  `json:"profile_id"`
		RequestID   string  `json:"request_id"`
		ID          string  `json:"id"`
		Instruction *string `json:"instruction"`
		When
	}
	if err := c.Decode(&in); err != nil {
		return followupMutation{}, err
	}
	cur, err := s.Get(ctx, c.Profile, in.ID)
	if err != nil {
		return followupMutation{}, err
	}
	if cur.State != StateActive {
		return followupMutation{}, invalid("inactive", map[string]any{"state": cur.State})
	}
	if c.Tool == ToolCancel {
		if in.Instruction != nil || !in.When.empty() {
			return followupMutation{}, invalid("cancel_id_only", nil)
		}
		next := cur
		next.State = StateCancelled
		return followupMutation{before: &cur, next: next, status: "cancelled"}, nil
	}
	if in.Instruction != nil {
		return followupMutation{}, invalid("edit_instruction", nil)
	}
	if in.When.empty() {
		return followupMutation{}, invalid("edit_timing", nil)
	}
	next, err := prepareEdit(cur, Edit{When: in.When}, c.SessionStartedAt)
	return followupMutation{before: &cur, next: next, status: "edited", timed: true}, err
}

func (m followupMutation) review(title string) (*toolbroker.Review, error) {
	detail, err := json.Marshal(ViewOf(m.next))
	if err != nil {
		return nil, err
	}
	before, err := json.Marshal(m.before)
	if err != nil {
		return nil, err
	}
	binding := sha256.Sum256(before)
	return &toolbroker.Review{Summary: title + ": " + Describe(m.next), Detail: detail,
		Binding: hex.EncodeToString(binding[:]), ResultClass: "receipt"}, nil
}

func (m followupMutation) apply(ctx context.Context, s *Service) (Followup, error) {
	if m.timed && m.next.DueTS <= s.o.Now().UnixMilli() {
		return Followup{}, invalid("reviewed_time_elapsed", nil)
	}
	if m.before == nil {
		return s.saveNew(ctx, m.next)
	}
	return s.saveChange(ctx, *m.before, m.next, m.status)
}

func mutationError(err error) error {
	var invalid *ValidationError
	switch {
	case errors.As(err, &invalid):
		return toolbroker.Errorf(toolbroker.ErrInvalidArgument, "%s", invalid.Msg)
	case errors.Is(err, ErrNotFound):
		return toolbroker.Errorf(toolbroker.ErrNotFound, "no such follow-up")
	case errors.Is(err, ErrConflict):
		return toolbroker.Errorf(toolbroker.ErrStaleReview, "the follow-up changed; list it again")
	default:
		return err
	}
}
