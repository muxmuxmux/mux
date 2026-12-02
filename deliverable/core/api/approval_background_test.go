package api

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"most/core/store"
	tb "most/core/toolbroker"
)

// bgChats adds one DM per network to the MCP fixture and returns their IDs by network.
func (f *mcpFixture) bgChats(t *testing.T, nets ...string) map[string]int64 {
	t.Helper()
	ctx := context.Background()
	out := map[string]int64{}
	for _, n := range nets {
		acct := n + ":me"
		if err := f.s.UpsertAccount(ctx, &store.Account{ID: acct, Kind: "chat", Network: n, State: "connected"}); err != nil {
			t.Fatal(err)
		}
		id, _, err := f.s.EnsureConversation(ctx, "!"+n+"-dm:mux.local", acct, "dm")
		if err != nil {
			t.Fatal(err)
		}
		out[n] = id
	}
	return out
}

func (f *mcpFixture) openBackground(t *testing.T, policy tb.Policy) tb.Principal {
	t.Helper()
	p, err := f.c.broker.Open(tb.Session{Source: tb.SourceMuxAIBackground, ID: "bg-" + t.Name(),
		Grant: tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true,
			Scopes: []tb.Scope{tb.ScopeChats, tb.ScopeChatSend}, Policy: policy},
		Limits: tb.Limits{ReadsPerMinute: 1000, ReadBurst: 1000}})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (f *mcpFixture) invokeSend(p tb.Principal, chat int64, body string) *tb.Result {
	raw, _ := json.Marshal(map[string]any{"profile_id": store.GlobalProfile, "route_ref": "chat:" + idStr(chat), "body": body})
	return f.c.broker.Invoke(context.Background(), p, "mux.send_message", raw, "")
}

func TestBackgroundPolicyAllowsSendWhateverTheInteractiveSetting(t *testing.T) {
	f := newMCPFixture(t)
	if err := f.c.setAssistantApprovalPolicy(tb.Policy{tb.GroupSend: tb.DecisionNever, tb.GroupDelete: tb.DecisionAllow}); err != nil {
		t.Fatal(err)
	}
	bg := f.c.BackgroundApprovalPolicy()
	if bg.Decide(tb.GroupSend) != tb.DecisionAllow || bg.Decide(tb.GroupDelete) != tb.DecisionAsk {
		t.Fatalf("background policy = %v", bg)
	}
	if f.c.AssistantApprovalPolicy().Decide(tb.GroupSend) != tb.DecisionNever {
		t.Fatal("the background policy changed the interactive setting")
	}
}

func TestBackgroundSendsRunOnlyToAllowedNetworks(t *testing.T) {
	f := newMCPFixture(t)
	sent := f.fakeSend()
	chats := f.bgChats(t, "whatsapp", "messenger", "gmessages", "discord", "instagram")
	p := f.openBackground(t, f.c.BackgroundApprovalPolicy())
	for _, chat := range []int64{f.signal, f.group, chats["whatsapp"], chats["messenger"], chats["gmessages"]} {
		before := sent.calls
		if r := f.invokeSend(p, chat, "on my way"); r.Error != nil || r.Proposal != nil || sent.calls != before+1 {
			t.Fatalf("background send to chat %d = %+v", chat, r)
		}
	}
	for _, n := range []string{"discord", "instagram"} {
		before := sent.calls
		r := f.invokeSend(p, chats[n], "on my way")
		if r.Error == nil || r.Error.Class != tb.ErrApprovalRequired || r.Proposal != nil || sent.calls != before {
			t.Fatalf("background send on %s = %+v", n, r)
		}
	}
}

func TestInteractiveMetaSendKeepsTheTapUnderAllow(t *testing.T) {
	f := newMCPFixture(t)
	sent := f.fakeSend()
	chats := f.bgChats(t, "whatsapp")
	p := f.open(t, tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true,
		Scopes: []tb.Scope{tb.ScopeChats, tb.ScopeChatSend}, Policy: tb.Policy{tb.GroupSend: tb.DecisionAllow}})
	r := f.call(t, p, "mux.send_message", map[string]any{"profile_id": store.GlobalProfile, "route_ref": "chat:" + idStr(chats["whatsapp"]), "body": "hi"})
	if r.Proposal == nil || sent.calls != 0 {
		t.Fatalf("interactive WhatsApp send under Allow = %+v", r)
	}
}

func TestBackgroundSendSkipsIncognitoChats(t *testing.T) {
	f := newMCPFixture(t)
	sent := f.fakeSend()
	if err := f.c.setChatIncognito(f.signal, store.GlobalProfile, true); err != nil {
		t.Skipf("Incognito needs more fixture state: %v", err)
	}
	p := f.openBackground(t, f.c.BackgroundApprovalPolicy())
	r := f.invokeSend(p, f.signal, "hi")
	if r.Error == nil || r.Error.Class != tb.ErrApprovalRequired || sent.calls != 0 {
		t.Fatalf("background send in Incognito = %+v", r)
	}
}

func TestBackgroundSendsAreRateLimited(t *testing.T) {
	f := newMCPFixture(t)
	sent := f.fakeSend()
	now := time.Unix(1_800_000_000, 0)
	f.c.cfg.Now = func() time.Time { return now }
	p := f.openBackground(t, f.c.BackgroundApprovalPolicy())
	for i := range autoSendPerChatHour {
		if r := f.invokeSend(p, f.signal, "ping "+itoa(i)); r.Error != nil {
			t.Fatalf("send %d = %+v", i, r)
		}
	}
	r := f.invokeSend(p, f.signal, "one too many")
	if r.Error == nil || r.Error.Class != tb.ErrRateLimited || sent.calls != autoSendPerChatHour {
		t.Fatalf("over-limit background send = %+v calls=%d", r, sent.calls)
	}
	// Another chat still has room, and the hour passing frees this one.
	if r := f.invokeSend(p, f.group, "other chat"); r.Error != nil {
		t.Fatalf("other chat = %+v", r)
	}
	now = now.Add(61 * time.Minute)
	if r := f.invokeSend(p, f.signal, "next hour"); r.Error != nil {
		t.Fatalf("after an hour = %+v", r)
	}
}

func TestAutoSendLimiterDailyCaps(t *testing.T) {
	var l autoSendLimiter
	now := time.Unix(1_800_000_000, 0)
	for i := range autoSendPerChatDay {
		if why := l.take(now.Add(time.Duration(i)*2*time.Hour), tb.SourceMuxAIBackground, []string{"1"}); why != "" {
			t.Fatalf("send %d: %s", i, why)
		}
	}
	if l.take(now.Add(21*time.Hour), tb.SourceMuxAIBackground, []string{"1"}) == "" {
		t.Fatal("per-chat daily cap not applied")
	}
	if l.take(now.Add(21*time.Hour), tb.SourceMCPClient, []string{"1"}) != "" {
		t.Fatal("interactive sends share the background budget")
	}
	var g autoSendLimiter
	chats := make([]string, autoSendPerDay+1)
	for i := range chats {
		chats[i] = itoa(i)
	}
	if g.take(now, tb.SourceMuxAIBackground, chats) == "" {
		t.Fatal("a send to more chats than the daily cap ran")
	}
	if g.take(now, tb.SourceMuxAIBackground, chats[:autoSendPerDay]) != "" {
		t.Fatal("a refused send was counted")
	}
}
