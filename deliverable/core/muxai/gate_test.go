package muxai

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
)

// gatedRegistry is fakeRegistry with sends allowed by the user's settings, but the broker's safety
// gate still asks for the user's tap (a network that forbids automation): a send without an
// approval ref comes back as a pending proposal.
type gatedRegistry struct {
	*fakeRegistry
	mu       sync.Mutex
	declined []string
	approved []string
}

func (g *gatedRegistry) List(ctx context.Context, p Principal) ([]ToolDescriptor, error) {
	ds, err := g.fakeRegistry.List(ctx, p)
	for i := range ds {
		if ds[i].Name == "mux.send_message" {
			ds[i].AutoApproved = true
		}
	}
	return ds, err
}

func (g *gatedRegistry) Invoke(ctx context.Context, p Principal, name string, args json.RawMessage, a *ApprovalRef) (ToolResult, error) {
	if name == "mux.send_message" && a == nil {
		return ToolResult{Pending: &Proposal{ID: "op_1", Summary: "Send to Alice on Discord", Group: "send"}}, nil
	}
	return g.fakeRegistry.Invoke(ctx, p, name, args, a)
}

func (g *gatedRegistry) Propose(context.Context, Principal, string, json.RawMessage) (Proposal, error) {
	g.fakeRegistry.t.Error("a gated send must reuse the broker's proposal, not create a second one")
	return Proposal{}, nil
}

func (g *gatedRegistry) Approve(id string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.approved = append(g.approved, id)
	return "ref_" + id, nil
}

func (g *gatedRegistry) Decline(id string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.declined = append(g.declined, id)
	return nil
}

// An allowed send that the safety gate keeps on a card shows the real card, waits for the tap and
// then reports the real outcome, instead of stopping with "approval required".
func TestGatedAllowedSendShowsACardAndSendsOnApproval(t *testing.T) {
	args := `{"text":"Running late.","to":"alice"}`
	m := newMockAPI(t,
		reply{calls: []scriptedCall{{"call_1", "mux__send_message", args}}, model: "m"},
		reply{text: "Sent.", model: "m"},
	)
	s := &memSession{}
	prompt := "Send Alice a message that I'm running late"
	s.user(prompt)
	reg := &gatedRegistry{fakeRegistry: &fakeRegistry{t: t}}
	turn := newTurn(adapters(m)["responses"], s, reg, prompt)
	res := turn.Run(context.Background())
	if res.Status != StatusAwaiting || res.Pending == nil || res.Pending.Proposal == nil || res.Pending.Proposal.ID != "op_1" {
		t.Fatalf("no card for the gated send: %s %+v %v", res.Status, res.Pending, res.Err)
	}
	if res.Pending.Proposal.Group != "send" || len(reg.sideEffects()) != 0 {
		t.Fatalf("card %+v effects %v", res.Pending.Proposal, reg.sideEffects())
	}
	res = turn.Resume(context.Background(), *res.Pending, Approve)
	if res.Status != StatusCompleted {
		t.Fatalf("resume %s %v", res.Status, res.Err)
	}
	if fx := reg.sideEffects(); len(fx) != 1 || !strings.Contains(fx[0], "Running late.") {
		t.Fatalf("not sent after approval: %v", fx)
	}
	if len(reg.approved) != 1 || reg.approved[0] != "op_1" {
		t.Fatalf("approved %v", reg.approved)
	}
}

// Declining the gated card sends nothing and tells the model so.
func TestGatedAllowedSendDeclined(t *testing.T) {
	m := newMockAPI(t,
		reply{calls: []scriptedCall{{"call_1", "mux__send_message", `{"text":"Hi","to":"alice"}`}}, model: "m"},
		reply{text: "Not sent.", model: "m"},
	)
	s := &memSession{}
	prompt := "Send Alice hi"
	s.user(prompt)
	reg := &gatedRegistry{fakeRegistry: &fakeRegistry{t: t}}
	turn := newTurn(adapters(m)["responses"], s, reg, prompt)
	res := turn.Run(context.Background())
	if res.Pending == nil {
		t.Fatalf("no card: %s %v", res.Status, res.Err)
	}
	res = turn.Resume(context.Background(), *res.Pending, Decline)
	if res.Status != StatusCompleted || len(reg.sideEffects()) != 0 {
		t.Fatalf("%s effects %v", res.Status, reg.sideEffects())
	}
	if len(reg.declined) != 1 || reg.declined[0] != "op_1" {
		t.Fatalf("declined %v", reg.declined)
	}
	found := false
	for _, it := range s.items {
		if it.Kind == KindToolResult && it.CallID == "call_1" && strings.Contains(string(it.Result), "declined") {
			found = true
		}
	}
	if !found {
		t.Fatal("the model was not told the user declined")
	}
}

// A background turn never shows a card: the gated send is withdrawn and refused.
func TestGatedAllowedSendInBackgroundIsRefused(t *testing.T) {
	m := newMockAPI(t,
		reply{calls: []scriptedCall{{"call_1", "mux__send_message", `{"text":"Hi","to":"alice"}`}}, model: "m"},
		reply{text: "Could not send.", model: "m"},
	)
	s := &memSession{}
	prompt := "Send Alice hi"
	s.user(prompt)
	reg := &gatedRegistry{fakeRegistry: &fakeRegistry{t: t}}
	turn := newTurn(adapters(m)["responses"], s, reg, prompt)
	turn.Principal.Background = true
	res := turn.Run(context.Background())
	if res.Pending != nil || len(reg.sideEffects()) != 0 {
		t.Fatalf("background card or send: %+v %v", res.Pending, reg.sideEffects())
	}
	if len(reg.declined) != 1 {
		t.Fatalf("the proposal was not withdrawn: %v", reg.declined)
	}
}
