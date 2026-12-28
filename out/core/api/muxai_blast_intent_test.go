package api

import (
	"context"
	"testing"

	"most/core/store"
	tb "most/core/toolbroker"
)

func TestMuxAIBlastActionsKeepTheirExactReviewAndScope(t *testing.T) {
	f := newMCPFixture(t)
	ctx := context.Background()
	var saves, sends int
	f.c.mcp.saveBlast = func(blastGroupParams) (int64, error) { saves++; return 9, nil }
	f.c.mcp.sendBlast = func(int64, string) (int64, error) { sends++; return 7, nil }
	open := func(id string, scope tb.Scope) tb.Principal {
		t.Helper()
		p, err := f.c.broker.Open(tb.Session{Source: tb.SourceMuxAI, ID: id, Grant: tb.Grant{
			Profiles: []string{store.GlobalProfile}, AllAccounts: true,
			Scopes: []tb.Scope{tb.ScopeBlasts, tb.ScopeBlastsWrite, tb.ScopeBlastsSend, tb.ScopeChats, tb.ScopeChatSend},
			Policy: tb.Policy{tb.GroupLocal: tb.DecisionAsk, tb.GroupSend: tb.DecisionAllow},
		}})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.c.broker.SetIntent(p, []tb.Scope{scope}); err != nil {
			t.Fatal(err)
		}
		return p
	}
	save := map[string]any{"profile_id": store.GlobalProfile, "name": "Projects",
		"audience_route_refs": []string{"chat:" + idStr(f.signal)}}
	send := map[string]any{"profile_id": store.GlobalProfile, "blast_id": "999999", "expected_revision": 1, "body": "Synthetic notice"}
	saveCaller := open("save-blast", tb.ScopeBlastsWrite)
	if out := f.call(t, saveCaller, "mux.blast_send", send); out.Error == nil || out.Error.Class != tb.ErrApprovalRequired {
		t.Fatalf("saving an audience accepted sending: %+v", out)
	}
	ordinary := open("send-message", tb.ScopeChatSend)
	if out := f.call(t, ordinary, "mux.blast_send", send); out.Error == nil || out.Error.Class != tb.ErrApprovalRequired {
		t.Fatalf("an ordinary send accepted a Blast send: %+v", out)
	}
	r := f.call(t, saveCaller, "mux.blast_save", save)
	if r.Error != nil || r.Proposal == nil || saves != 0 {
		t.Fatalf("saving an audience ignored Ask: %+v", r)
	}
	ref, err := f.c.broker.Approve(r.Proposal.ID)
	if err != nil {
		t.Fatal(err)
	}
	if out := f.c.broker.ExecuteApproved(ctx, ref); out.Error != nil || saves != 1 {
		t.Fatalf("reviewed audience save failed: %+v, writes=%d", out, saves)
	}
	sendCaller := open("send-blast", tb.ScopeBlastsSend)
	direct := map[string]any{"profile_id": store.GlobalProfile, "route_ref": "chat:" + idStr(f.signal), "body": "Synthetic notice"}
	if out := f.call(t, sendCaller, "mux.send_message", direct); out.Error == nil || out.Error.Class != tb.ErrApprovalRequired {
		t.Fatalf("a Blast request accepted a substitute single-chat send: %+v", out)
	}
	if out := f.call(t, sendCaller, "mux.blast_send", send); out.Error == nil || out.Error.Class != tb.ErrNotFound || sends != 0 {
		t.Fatalf("Blast send did not require an exact saved audience: %+v, writes=%d", out, sends)
	}
}
