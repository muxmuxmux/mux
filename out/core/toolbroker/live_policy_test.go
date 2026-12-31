package toolbroker

import (
	"context"
	"encoding/json"
	"testing"
)

func TestAssistantPolicyRefreshPreservesPendingAndInvalidatesIssuedApproval(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	open := func(src Source, id string, policy Policy) Principal {
		t.Helper()
		g := fullGrant
		g.Policy = policy
		p, err := f.b.Open(Session{Source: src, ID: id, Grant: g})
		if err != nil {
			t.Fatal(err)
		}
		if src == SourceMuxAI {
			if err := f.b.SetIntent(p, []Scope{ScopeChatSend}); err != nil {
				t.Fatal(err)
			}
		}
		return p
	}
	assistant := open(SourceMuxAI, "assistant", nil)
	mcp := open(SourceMCPClient, "mcp", Policy{GroupSend: DecisionNever})
	bg := open(SourceMuxAIBackground, "scheduled", nil)
	call := func(p Principal, tag string) *Result {
		return f.b.Propose(ctx, p, "mux.send_message", json.RawMessage(`{"profile_id":"p1","body":"`+tag+`"}`))
	}
	pending, approved := call(assistant, "pending"), call(assistant, "approved")
	if pending.Proposal == nil || approved.Proposal == nil {
		t.Fatalf("missing fixture reviews: %+v, %+v", pending, approved)
	}
	oldRef, err := f.b.Approve(approved.Proposal.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.b.SetAssistantPolicies(Policy{GroupSend: DecisionNever}, Policy{GroupSend: DecisionAllow})
	if out := call(assistant, "blocked"); out.Error == nil || len(f.sent) != 0 {
		t.Fatalf("assistant sent while blocked: %+v", out)
	}
	if p, _ := f.b.Proposal(pending.Proposal.ID); p.State != OpPending {
		t.Fatalf("pending review = %s", p.State)
	}
	if out := call(bg, "background"); out.Error != nil || len(f.sent) != 1 {
		t.Fatalf("background Send override: %+v", out)
	}
	if out := call(mcp, "external"); out.Error == nil || len(f.sent) != 1 {
		t.Fatalf("external policy changed: %+v", out)
	}
	f.b.SetAssistantPolicies(Policy{GroupSend: DecisionAllow}, Policy{GroupSend: DecisionAllow})
	if out := f.b.ExecuteApproved(ctx, oldRef); out.Error == nil || len(f.sent) != 1 {
		t.Fatalf("old ref became usable after permitting the group again: %+v", out)
	}
	ref, err := f.b.Approve(pending.Proposal.ID)
	if err != nil {
		t.Fatal(err)
	}
	if out := f.b.ExecuteApproved(ctx, ref); out.Error != nil || len(f.sent) != 2 {
		t.Fatalf("explicit pending review was not retained: %+v", out)
	}
}

func TestAssistantPolicyNeverInterruptsPreparedDispatch(t *testing.T) {
	ctx := context.Background()
	b := New(Options{})
	writes := 0
	b.MustRegister(RegistryMux, Tool{
		Name: syntheticWrite, Group: GroupSend, Scopes: []Scope{ScopeChatSend}, Approval: ApprovalAlways,
		Prepare: func(context.Context, *Call) (*Review, error) {
			b.SetAssistantPolicies(Policy{GroupSend: DecisionNever}, nil)
			b.SetAssistantPolicies(Policy{GroupSend: DecisionAllow}, nil)
			return &Review{Summary: "Synthetic action"}, nil
		},
		Execute: func(context.Context, *Call, *Review) (*Result, error) {
			writes++
			return &Result{}, nil
		},
	})
	g := fullGrant
	g.Policy = Policy{GroupSend: DecisionAllow}
	p, err := b.Open(Session{Source: SourceMuxAI, ID: "assistant", Grant: g})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.SetIntent(p, []Scope{ScopeChatSend}); err != nil {
		t.Fatal(err)
	}
	if out := b.Propose(ctx, p, syntheticWrite, syntheticArgs); out.Error == nil || out.Error.Class != ErrDenied || writes != 0 {
		t.Fatalf("stale automatic dispatch returned %+v, %d effects", out, writes)
	}
}
