package muxfollowup

import (
	"context"
	"encoding/json"
	"slices"
	"sync"

	"most/core/muxai"
	"most/core/prompts"
)

// ToolNeedsTap is the host tool a follow-up's background run calls when its instruction needs an
// action that needs the user's approval. A background turn can show no approval card, so the run
// does nothing and the chat tells the user plainly what needs their tap (mux-ai.md "Running").
const ToolNeedsTap = "mux.needs_tap"

// tapActions are the action kinds the model may name, with the host's words for them. The card
// never quotes the model.
var tapActions = []string{"send_message", "send_email", "draft", "chat_action", "calendar", "contacts", "delete", "device", "settings", "followup", "other_change"}

// TapActions lists the action kinds in a stable order.
func TapActions() []string {
	out := slices.Clone(tapActions)
	slices.Sort(out)
	return out
}

// TapPhrase is the host's words for an action kind.
func TapPhrase(action string) string {
	if !slices.Contains(tapActions, action) {
		action = "other_change"
	}
	return prompts.MustRender("tools/mux__needs_tap/responses/phrase.mustache", map[string]any{action: true})
}

// TapCardText is the needs-tap card's text.
func TapCardText(action string) string {
	return prompts.MustRender("tools/mux__needs_tap/responses/card.mustache", map[string]any{"action": TapPhrase(action)})
}

// TapRegistry is an in-process registry with the one host tool ToolNeedsTap, for a follow-up's
// run. It records which action kinds the run wanted; it has no other effect.
type TapRegistry struct {
	mu     sync.Mutex
	wanted []string
}

// List offers ToolNeedsTap as a read: it changes nothing outside this run.
func (r *TapRegistry) List(context.Context, muxai.Principal) ([]muxai.ToolDescriptor, error) {
	declaration := prompts.MustTool("mux__needs_tap")
	return []muxai.ToolDescriptor{{Name: ToolNeedsTap, Class: muxai.ClassRead, Sequential: true,
		Schema: declaration.Input, Description: declaration.Description}}, nil
}

// Invoke records the wanted action kind.
func (r *TapRegistry) Invoke(_ context.Context, _ muxai.Principal, name string, args json.RawMessage, _ *muxai.ApprovalRef) (muxai.ToolResult, error) {
	if name != ToolNeedsTap {
		return muxai.ToolResult{ErrorClass: "not_found"}, nil
	}
	var in struct {
		Action string `json:"action"`
	}
	_ = json.Unmarshal(args, &in)
	if !slices.Contains(tapActions, in.Action) {
		in.Action = "other_change"
	}
	r.mu.Lock()
	if !slices.Contains(r.wanted, in.Action) {
		r.wanted = append(r.wanted, in.Action)
	}
	r.mu.Unlock()
	b := prompts.MustJSON("tools/mux__needs_tap/responses/success.mustache", nil)
	return muxai.ToolResult{Data: b}, nil
}

// Wanted returns the action kinds the run asked the user's tap for, in order.
func (r *TapRegistry) Wanted() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.wanted)
}
