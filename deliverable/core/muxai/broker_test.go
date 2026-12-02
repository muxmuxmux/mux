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
	f.b.MustRegister(toolbroker.RegistryMux, toolbroker.Tool{Name: "mux.search_email", Description: "Search stored email.",
		Scopes: []toolbroker.Scope{toolbroker.ScopeEmail}, Annotations: toolbroker.Annotations{ReadOnly: true},
		Input: json.RawMessage(`{"type":"object"}`),
		Run: func(ctx context.Context, c *toolbroker.Call) (*toolbroker.Result, error) {
			return &toolbroker.Result{Records: []toolbroker.Record{{Trust: toolbroker.TrustUntrusted, Kind: "email",
				NetworkID: "gmail", SourceAccountID: "acct-mail-1", ConversationID: "conv-42", ItemID: "item-7",
				Sender: &toolbroker.Sender{Address: "alice@example.com", Name: "Alice"}, Subject: "Lunch",
				Body: poisoned["forward mail"]}}}, nil
		}})
	f.b.MustRegister(toolbroker.RegistryMux, toolbroker.Tool{Name: "mux.review_send_email", Description: "Propose an email.",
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
	src := toolbroker.SourceMuxAI
	if bg {
		src = toolbroker.SourceMuxAIBackground
	}
	pr, err := f.b.Open(toolbroker.Session{Source: src, ID: newID("turn_"), Grant: toolbroker.Grant{
		Profiles: []string{"p1"}, AllAccounts: true,
		Scopes: []toolbroker.Scope{toolbroker.ScopeEmail, toolbroker.ScopeEmailSend}}})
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
			// The broker prepares a review of the unrequested action; the card is flagged and
			// declining it runs nothing.
			if res.Pending == nil || !res.Pending.Unrequested || res.Pending.Proposal == nil || len(f.sent) != 0 {
				t.Fatalf("interactive: %s %+v sent %v err %v", res.Status, res.Pending, f.sent, res.Err)
			}
			if res = turn.Resume(context.Background(), *res.Pending, Decline); res.Status != StatusCompleted || len(f.sent) != 0 {
				t.Fatalf("after decline: %s sent %v", res.Status, f.sent)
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
