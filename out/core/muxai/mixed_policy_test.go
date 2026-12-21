package muxai

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"most/core/toolbroker"
)

func TestBrokerMixedActionPolicyReturnsExactCallOutcome(t *testing.T) {
	for _, tc := range []struct {
		name        string
		action      string
		organize    toolbroker.Decision
		delete      toolbroker.Decision
		safetyGate  bool
		wantPending bool
		wantGroup   toolbroker.Group
		decision    Decision
		wantStatus  string
		wantEffect  bool
	}{
		{name: "allowed reaction", action: "react", organize: toolbroker.DecisionAllow, delete: toolbroker.DecisionAsk, wantEffect: true},
		{name: "allowed deletion", action: "delete", organize: toolbroker.DecisionAsk, delete: toolbroker.DecisionAllow, wantEffect: true},
		{name: "blocked deletion", action: "delete", organize: toolbroker.DecisionAsk, delete: toolbroker.DecisionNever, wantStatus: "denied"},
		{name: "delete after approval", action: "delete", organize: toolbroker.DecisionAllow, delete: toolbroker.DecisionAsk,
			wantPending: true, wantGroup: toolbroker.GroupDelete, decision: Approve, wantEffect: true},
		{name: "required safety review", action: "react", organize: toolbroker.DecisionAllow, delete: toolbroker.DecisionAsk,
			safetyGate: true, wantPending: true, decision: Decline, wantStatus: "declined"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const safetyReason = "This fixture action requires a safety review"
			b := toolbroker.New(toolbroker.Options{
				ApprovalWait: time.Second,
				AutoBlock: func(_ toolbroker.Source, _ toolbroker.Group, _ *toolbroker.Review) string {
					if tc.safetyGate {
						return safetyReason
					}
					return ""
				},
			})
			type actionArgs struct {
				ProfileID string `json:"profile_id,omitempty"`
				Action    string `json:"action"`
			}
			var performed []string
			b.MustRegister(toolbroker.RegistryMux, toolbroker.Tool{
				Name: "mux.message_action", Group: toolbroker.GroupOrganize, OtherGroups: []toolbroker.Group{toolbroker.GroupDelete},
				Description: "Act on a fixture message", Scopes: []toolbroker.Scope{toolbroker.ScopeChats}, Approval: toolbroker.ApprovalAlways,
				Input: json.RawMessage(`{"type":"object","properties":{"profile_id":{"type":"string"},"action":{"type":"string"}}}`),
				GroupOf: func(c *toolbroker.Call) toolbroker.Group {
					var in actionArgs
					if c.Decode(&in) == nil && in.Action == "delete" {
						return toolbroker.GroupDelete
					}
					return toolbroker.GroupOrganize
				},
				ActionScopes: func(c *toolbroker.Call) []toolbroker.Scope {
					var in actionArgs
					if c.Decode(&in) == nil && in.Action == "delete" {
						return []toolbroker.Scope{toolbroker.ScopeChatDelete}
					}
					return []toolbroker.Scope{toolbroker.ScopeChatReact}
				},
				Prepare: func(_ context.Context, c *toolbroker.Call) (*toolbroker.Review, error) {
					return &toolbroker.Review{Summary: "Act on a fixture message", Detail: c.Args}, nil
				},
				Execute: func(_ context.Context, c *toolbroker.Call, _ *toolbroker.Review) (*toolbroker.Result, error) {
					var in actionArgs
					if err := c.Decode(&in); err != nil {
						return nil, err
					}
					if !c.Approved || c.AutoApproved == tc.wantPending {
						t.Errorf("wrong approval path for %q: approved=%t auto=%t", in.Action, c.Approved, c.AutoApproved)
					}
					performed = append(performed, in.Action)
					r := &toolbroker.Result{}
					return r, r.SetData(map[string]string{"performed": in.Action})
				},
			})
			pr, err := b.Open(toolbroker.Session{Source: toolbroker.SourceMuxAI, ID: "fixture", Grant: toolbroker.Grant{
				Profiles: []string{"p1"}, AllAccounts: true,
				Scopes: []toolbroker.Scope{toolbroker.ScopeChats, toolbroker.ScopeChatReact, toolbroker.ScopeChatDelete},
				Policy: toolbroker.Policy{toolbroker.GroupOrganize: tc.organize, toolbroker.GroupDelete: tc.delete},
			}})
			if err != nil {
				t.Fatal(err)
			}
			const prompt = "React to the first message and delete my second message"
			intent := DeriveIntent(prompt)
			if err := b.SetIntent(pr, intent.BrokerScopes()); err != nil {
				t.Fatal(err)
			}
			args, _ := json.Marshal(actionArgs{Action: tc.action})
			m := newMockAPI(t, reply{calls: []scriptedCall{{"action1", "mux__message_action", string(args)}}},
				reply{text: "I received the tool outcome."}, reply{text: "The call already has a result."})
			s := &memSession{}
			s.user(prompt)
			turn := newTurn(adapters(m)["responses"], s, &BrokerRegistry{Broker: b, Principal: pr, Profile: "p1"}, prompt)
			ctx := context.Background()
			res := turn.Run(ctx)
			if tc.wantPending {
				if res.Status != StatusAwaiting || res.Pending == nil || res.Pending.Proposal == nil || len(performed) != 0 {
					t.Fatalf("expected a nonblocking card before any effect: %+v; ran %v", res, performed)
				}
				proposal := res.Pending.Proposal
				if proposal.Group != string(tc.wantGroup) || (proposal.Reason == safetyReason) != tc.safetyGate {
					t.Fatalf("wrong action group or safety reason: %+v", proposal)
				}
				approval := *res.Pending
				res = turn.Resume(ctx, approval, tc.decision)
				if tc.decision == Approve && res.Status == StatusCompleted {
					// A repeated decision cannot execute an already resolved call.
					turn.Resume(ctx, approval, Approve)
				}
			}
			if res.Status != StatusCompleted || res.Pending != nil {
				t.Fatalf("expected a completed call: %+v", res)
			}
			if tc.wantEffect {
				if len(performed) != 1 || performed[0] != tc.action {
					t.Fatalf("expected one execution of %q, got %v", tc.action, performed)
				}
			} else if len(performed) != 0 {
				t.Fatalf("blocked action still executed: %v", performed)
			}
			items, err := s.Items(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var results int
			for _, it := range items {
				if it.Kind != KindToolResult || it.CallID != "action1" {
					continue
				}
				results++
				var outcome struct {
					Status string            `json:"status"`
					Reason string            `json:"reason"`
					Data   map[string]string `json:"data"`
				}
				if err := json.Unmarshal(it.Result, &outcome); err != nil {
					t.Fatal(err)
				}
				if tc.wantEffect && (it.IsError || it.Synthetic || outcome.Data["performed"] != tc.action) {
					t.Fatalf("executed action lost its real outcome: %s", it.Result)
				}
				if !tc.wantEffect && (!it.IsError || outcome.Status != tc.wantStatus) {
					t.Fatalf("expected %q, got %s", tc.wantStatus, it.Result)
				}
				if tc.wantStatus == "denied" && outcome.Reason != "approval_policy" {
					t.Fatalf("expected precise denial reason, got %s", it.Result)
				}
			}
			if results != 1 {
				t.Fatalf("expected one result for the call, got %d", results)
			}
		})
	}
}
