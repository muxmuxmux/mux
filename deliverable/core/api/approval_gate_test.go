package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"most/core/store"
	tb "most/core/toolbroker"
)

func (f *mcpFixture) openAssistant(t *testing.T) tb.Principal {
	t.Helper()
	p, err := f.c.broker.Open(tb.Session{Source: tb.SourceMuxAI, ID: "turn-" + t.Name(),
		Grant: tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true,
			Scopes: []tb.Scope{tb.ScopeChats, tb.ScopeChatSend}, Policy: f.c.AssistantApprovalPolicy()},
		Limits: tb.Limits{ReadsPerMinute: 1000, ReadBurst: 1000}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.c.broker.SetIntent(p, []tb.Scope{tb.ScopeChatSend}); err != nil {
		t.Fatal(err)
	}
	return p
}

func (f *mcpFixture) proposeSend(p tb.Principal, chat int64) *tb.Result {
	raw, _ := json.Marshal(map[string]any{"profile_id": store.GlobalProfile, "route_ref": "chat:" + idStr(chat), "body": "hi"})
	return f.c.broker.Propose(context.Background(), p, "mux.send_message", raw)
}

func allowAll(t *testing.T, c *Core) {
	t.Helper()
	pol := tb.Policy{}
	for _, g := range tb.Groups {
		pol[g] = tb.DecisionAllow
	}
	if err := c.setAssistantApprovalPolicy(pol); err != nil {
		t.Fatal(err)
	}
}

// A card the safety gate raises under Allow says why, and offers no Always allow.
func TestGateCardUnderAllowSaysWhy(t *testing.T) {
	f := newMCPFixture(t)
	sent := f.fakeSend()
	allowAll(t, f.c)
	chats := f.bgChats(t, "whatsapp", "discord")
	p := f.openAssistant(t)
	for n, want := range map[string]string{"whatsapp": "WhatsApp can ban accounts for automated sends, so mux always asks here",
		"discord": "Discord can ban accounts for automated sends, so mux always asks here"} {
		r := f.proposeSend(p, chats[n])
		if r.Proposal == nil || sent.calls != 0 {
			t.Fatalf("%s under Allow = %+v", n, r)
		}
		op, _ := f.c.broker.Proposal(r.Proposal.ID)
		if op.Reason != want || op.CardGroup() != "" || r.Proposal.Reason != want {
			t.Fatalf("%s card reason %q group %q", n, op.Reason, op.CardGroup())
		}
	}
	if r := f.proposeSend(p, f.signal); r.Proposal != nil || r.Error != nil || sent.calls != 1 {
		t.Fatalf("Signal under Allow = %+v", r)
	}
}

// The opt-in lifts the network rule for the mux assistant only; Incognito and MCP clients keep
// their cards.
func TestBanRiskOptInLiftsTheNetworkRuleForTheAssistant(t *testing.T) {
	f := newMCPFixture(t)
	sent := f.fakeSend()
	allowAll(t, f.c)
	chats := f.bgChats(t, "whatsapp")
	call := func(method string, params any) map[string]any {
		raw, _ := json.Marshal(params)
		res, _, err := f.c.handleApprovalPolicy(method, raw)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(res)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return m
	}
	got := call("approval.policy.get", nil)
	if got["ban_risk_allowed"] != false || len(got["exceptions"].([]any)) != 3 {
		t.Fatalf("get = %v", got)
	}
	call("approval.policy.ban_risk", map[string]bool{"allowed": true})
	if !f.c.AssistantAllowsBanRiskNetworks() || call("approval.policy.get", nil)["ban_risk_allowed"] != true {
		t.Fatal("opt-in not saved")
	}
	p := f.openAssistant(t)
	if r := f.proposeSend(p, chats["whatsapp"]); r.Proposal != nil || r.Error != nil || sent.calls != 1 {
		t.Fatalf("WhatsApp with the opt-in = %+v", r)
	}
	mcp := f.open(t, tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true,
		Scopes: []tb.Scope{tb.ScopeChats, tb.ScopeChatSend}, Policy: tb.Policy{tb.GroupSend: tb.DecisionAllow}})
	if r := f.proposeSend(mcp, chats["whatsapp"]); r.Proposal == nil || sent.calls != 1 {
		t.Fatalf("MCP client WhatsApp with the opt-in = %+v", r)
	}
	if err := f.c.setChatIncognito(chats["whatsapp"], store.GlobalProfile, true); err != nil {
		t.Fatal(err)
	}
	r := f.proposeSend(p, chats["whatsapp"])
	if r.Proposal == nil || sent.calls != 1 || !strings.Contains(r.Proposal.Reason, "Incognito") {
		t.Fatalf("Incognito with the opt-in = %+v", r)
	}
	call("approval.policy.ban_risk", map[string]bool{"allowed": false})
	if f.c.AssistantAllowsBanRiskNetworks() {
		t.Fatal("opt-in not turned off")
	}
}

// One unknown entry in the stored policy keeps the user's other choices.
func TestStoredPolicyKeepsValidChoicesPastAnUnknownGroup(t *testing.T) {
	f := newMCPFixture(t)
	if err := f.s.SetMeta(context.Background(), assistantPolicyKey, `{"send":"allow","organize":"allow","edit":"allow","delete":"sometimes"}`); err != nil {
		t.Fatal(err)
	}
	pol := f.c.AssistantApprovalPolicy()
	if pol.Decide(tb.GroupSend) != tb.DecisionAllow || pol.Decide(tb.GroupOrganize) != tb.DecisionAllow ||
		pol.Decide(tb.GroupDelete) != tb.DecisionAsk || len(pol) != 2 {
		t.Fatalf("policy = %v", pol)
	}
}
