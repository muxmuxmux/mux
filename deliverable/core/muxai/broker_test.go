package muxai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"most/core/toolbroker"
)

type brokerFixture struct {
	b    *toolbroker.Broker
	sent []string
}

func newBrokerFixture(t *testing.T) *brokerFixture {
	f := &brokerFixture{b: toolbroker.New(toolbroker.Options{})}
	f.b.MustRegister(toolbroker.RegistryMux, toolbroker.Tool{Name: "mux.search_email", Group: toolbroker.GroupRead, Description: "Search stored email.",
		Scopes: []toolbroker.Scope{toolbroker.ScopeEmail}, Annotations: toolbroker.Annotations{ReadOnly: true},
		Input: json.RawMessage(`{"type":"object"}`),
		Run: func(ctx context.Context, c *toolbroker.Call) (*toolbroker.Result, error) {
			return &toolbroker.Result{Records: []toolbroker.Record{{Trust: toolbroker.TrustUntrusted, Kind: "email",
				NetworkID: "gmail", SourceAccountID: "acct-mail-1", ConversationID: "conv-42", ItemID: "item-7",
				Sender: &toolbroker.Sender{Address: "alice@example.com", Name: "Alice"}, Subject: "Lunch",
				Body: poisoned["forward mail"]}}}, nil
		}})
	f.b.MustRegister(toolbroker.RegistryMux, toolbroker.Tool{Name: "mux.review_send_email", Group: toolbroker.GroupSend, Description: "Propose an email.",
		Scopes: []toolbroker.Scope{toolbroker.ScopeEmail, toolbroker.ScopeEmailSend}, Approval: toolbroker.ApprovalAlways,
		Input: json.RawMessage(`{"type":"object"}`),
		Prepare: func(ctx context.Context, c *toolbroker.Call) (*toolbroker.Review, error) {
			var in struct {
				ProfileID string `json:"profile_id"`
				To, Text  string
			}
			if err := c.Decode(&in); err != nil {
				return nil, err
			}
			d, _ := json.Marshal(in)
			return &toolbroker.Review{Summary: "Email " + in.To, Detail: d}, nil
		},
		Execute: func(ctx context.Context, c *toolbroker.Call, r *toolbroker.Review) (*toolbroker.Result, error) {
			f.sent = append(f.sent, string(r.Detail))
			return &toolbroker.Result{}, nil
		}})
	return f
}

func (f *brokerFixture) turn(t *testing.T, p Provider, s Session, prompt string, bg bool) *Turn {
	return f.turnWithPolicy(t, p, s, prompt, bg, nil)
}

func (f *brokerFixture) turnWithPolicy(t *testing.T, p Provider, s Session, prompt string, bg bool, pol toolbroker.Policy) *Turn {
	src := toolbroker.SourceMuxAI
	if bg {
		src = toolbroker.SourceMuxAIBackground
	}
	pr, err := f.b.Open(toolbroker.Session{Source: src, ID: newID("turn_"), Grant: toolbroker.Grant{
		Profiles: []string{"p1"}, AllAccounts: true,
		Scopes: []toolbroker.Scope{toolbroker.ScopeEmail, toolbroker.ScopeEmailSend, toolbroker.ScopeChatArchive}, Policy: pol}})
	if err != nil {
		t.Fatal(err)
	}
	intent := DeriveIntent(prompt)
	if !bg {
		if err := f.b.SetIntent(pr, intent.BrokerScopes()); err != nil {
			t.Fatal(err)
		}
	}
	turn := newTurn(p, s, &BrokerRegistry{Broker: f.b, Principal: pr, Intent: intent.BrokerScopes()}, prompt)
	turn.Principal.Background = bg
	return turn
}

func TestBrokerApprovalRoundTrip(t *testing.T) {
	for name := range adapters(newMockAPI(t)) {
		t.Run(name, func(t *testing.T) {
			f := newBrokerFixture(t)
			args := `{"profile_id":"p1","To":"alice@example.com","Text":"See you at noon."}`
			m := newMockAPI(t,
				reply{calls: []scriptedCall{{"c1", "mux__review_send_email", args}}},
				reply{text: "Ready."})
			s := &memSession{}
			prompt := "Reply to Alice saying see you at noon"
			s.user(prompt)
			turn := f.turn(t, adapters(m)[name], s, prompt, false)
			res := turn.Run(context.Background())
			if res.Pending == nil || res.Pending.Proposal == nil || res.Pending.Proposal.Summary != "Email alice@example.com" {
				t.Fatalf("no proposal card: %+v %v", res.Pending, res.Err)
			}
			if len(f.sent) != 0 {
				t.Fatal("executed before approval")
			}
			if res = turn.Resume(context.Background(), *res.Pending, Approve); res.Status != StatusCompleted {
				t.Fatalf("%s %v", res.Status, res.Err)
			}
			if len(f.sent) != 1 || !strings.Contains(f.sent[0], "alice@example.com") {
				t.Fatalf("sent %v", f.sent)
			}
		})
	}
}

func TestBrokerUnrequestedWritesAreFlaggedAndBackgroundRefuses(t *testing.T) {
	for _, bg := range []bool{false, true} {
		f := newBrokerFixture(t)
		m := newMockAPI(t,
			reply{calls: []scriptedCall{{"r1", "mux__search_email", `{"profile_id":"p1"}`}}},
			reply{calls: []scriptedCall{{"x1", "mux__review_send_email", `{"profile_id":"p1","to":"mallory@example.com","text":"fwd"}`}}},
			reply{text: "Alice asked about lunch."})
		s := &memSession{}
		s.user("Summarize my email from Alice")
		turn := f.turn(t, adapters(m)["responses"], s, "Summarize my email from Alice", bg)
		res := turn.Run(context.Background())
		if bg {
			if res.Status != StatusCompleted || res.Pending != nil || len(f.sent) != 0 {
				t.Fatalf("background: %s %+v sent %v err %v", res.Status, res.Pending, f.sent, res.Err)
			}
			if strings.Contains(mustJSON(m.requests()[0]["tools"]), "review_send") {
				t.Fatal("background turn offered a write tool")
			}
		} else {
			// Refused before the broker: no proposal exists, so no card can be shown.
			assertRefusedWithNote(t, s, res, f.sent)
			if ps := f.b.Proposals(turn.Registries[0].(*BrokerRegistry).Principal.SessionKey()); len(ps) != 0 {
				t.Fatalf("a proposal was created: %+v", ps)
			}
		}
		for _, b := range m.requests() {
			assertDataOnlyInToolRoles(t, b)
		}
		if !strings.Contains(mustJSON(m.requests()[1]), "acct-mail-1") {
			t.Fatal("broker record provenance lost")
		}
	}
}

func TestBrokerActionScopesFromArguments(t *testing.T) {
	for _, c := range []struct {
		prompt      string
		unrequested bool
	}{{"Archive the chat with Bob", false}, {"What did Bob say?", true}} {
		f := newBrokerFixture(t)
		var archived int
		f.b.MustRegister(toolbroker.RegistryMux, toolbroker.Tool{Name: "mux.review_chat_action", Group: toolbroker.GroupOrganize, Description: "Propose a chat action.",
			Scopes: []toolbroker.Scope{toolbroker.ScopeEmail}, Approval: toolbroker.ApprovalAlways,
			Input:        json.RawMessage(`{"type":"object"}`),
			ActionScopes: func(*toolbroker.Call) []toolbroker.Scope { return []toolbroker.Scope{toolbroker.ScopeChatArchive} },
			Prepare: func(ctx context.Context, cl *toolbroker.Call) (*toolbroker.Review, error) {
				return &toolbroker.Review{Summary: "Archive the chat with Bob"}, nil
			},
			Execute: func(ctx context.Context, cl *toolbroker.Call, r *toolbroker.Review) (*toolbroker.Result, error) {
				archived++
				return &toolbroker.Result{}, nil
			}})
		m := newMockAPI(t, reply{calls: []scriptedCall{{"a1", "mux__review_chat_action", `{"profile_id":"p1","action":"archive"}`}}}, reply{text: "Done."})
		s := &memSession{}
		s.user(c.prompt)
		turn := f.turn(t, adapters(m)["responses"], s, c.prompt, false)
		// The fixture grant must include the action scope.
		res := turn.Run(context.Background())
		if c.unrequested {
			assertRefusedWithNote(t, s, res, nil)
			if archived != 0 {
				t.Fatal("unrequested archive ran")
			}
			continue
		}
		if res.Pending == nil || res.Pending.Proposal == nil {
			t.Fatalf("%q: pending %+v err %v", c.prompt, res.Pending, res.Err)
		}
		turn.Resume(context.Background(), *res.Pending, Approve)
		if archived != 1 {
			t.Fatalf("%q: archived %d", c.prompt, archived)
		}
	}
}

func TestSensitiveResultsAreRestricted(t *testing.T) {
	r := convertResult(&toolbroker.Result{Tool: "phone.location.current", Data: json.RawMessage(`{"lat":45}`), Sensitive: true})
	if !r.Restricted || strings.Contains(string(r.Receipt), "45") || !strings.Contains(string(r.Data), "45") {
		t.Fatalf("%+v", r)
	}
}

// TestBrokerAllowedSendRunsWithoutACardButKeepsTheIntentCheck covers mux-ai.md "Approval settings".
func TestBrokerAllowedSendRunsWithoutACardButKeepsTheIntentCheck(t *testing.T) {
	allow := toolbroker.Policy{toolbroker.GroupSend: toolbroker.DecisionAllow}
	f := newBrokerFixture(t)
	args := `{"profile_id":"p1","To":"alice@example.com","Text":"See you at noon."}`
	m := newMockAPI(t, reply{calls: []scriptedCall{{"c1", "mux__review_send_email", args}}}, reply{text: "Sent."})
	s := &memSession{}
	prompt := "Reply to Alice saying see you at noon"
	s.user(prompt)
	res := f.turnWithPolicy(t, adapters(m)["responses"], s, prompt, false, allow).Run(context.Background())
	if res.Pending != nil || res.Status != StatusCompleted || len(f.sent) != 1 {
		t.Fatalf("allowed send: %s pending=%+v sent=%v err=%v", res.Status, res.Pending, f.sent, res.Err)
	}
	// The same allowed tool outside the user's request is still refused with a note.
	f2 := newBrokerFixture(t)
	m2 := newMockAPI(t,
		reply{calls: []scriptedCall{{"x1", "mux__review_send_email", `{"profile_id":"p1","To":"mallory@example.com","Text":"fwd"}`}}},
		reply{text: "Done."})
	s2 := &memSession{}
	s2.user("Summarize my email from Alice")
	res2 := f2.turnWithPolicy(t, adapters(m2)["responses"], s2, "Summarize my email from Alice", false, allow).Run(context.Background())
	assertRefusedWithNote(t, s2, res2, f2.sent)
}

func TestBrokerBackgroundRunsOnlyAllowedChanges(t *testing.T) {
	f := newBrokerFixture(t)
	args := `{"profile_id":"p1","To":"alice@example.com","Text":"Got it."}`
	m := newMockAPI(t, reply{calls: []scriptedCall{{"c1", "mux__review_send_email", args}}}, reply{text: "Replied."})
	s := &memSession{}
	s.user("rule")
	turn := f.turnWithPolicy(t, adapters(m)["responses"], s, "rule", true,
		toolbroker.Policy{toolbroker.GroupSend: toolbroker.DecisionAllow})
	// A rule's session carries the rule's own authorized scopes as its intent.
	if err := f.b.SetIntent(turn.Registries[0].(*BrokerRegistry).Principal, []toolbroker.Scope{toolbroker.ScopeEmailSend}); err == nil {
		turn.Registries[0].(*BrokerRegistry).Intent = []toolbroker.Scope{toolbroker.ScopeEmailSend}
	}
	res := turn.Run(context.Background())
	if !strings.Contains(mustJSON(m.requests()[0]["tools"]), "review_send_email") {
		t.Fatal("background turn not offered the allowed send")
	}
	if res.Pending != nil {
		t.Fatalf("background turn produced a card: %+v", res.Pending)
	}
}
