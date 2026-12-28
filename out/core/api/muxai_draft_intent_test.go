package api

import (
	"context"
	"encoding/json"
	"testing"

	"most/core/muxai"
	"most/core/store"
	tb "most/core/toolbroker"
)

func TestMuxAIDraftWriteIntentCannotSubstituteDelete(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := context.Background()
	b := c.muxAIBroker()
	propose := func(p tb.Principal, tool string, params map[string]any) *tb.Result {
		args, _ := json.Marshal(params)
		return b.Propose(ctx, p, tool, args)
	}
	for _, source := range []tb.Source{tb.SourceMuxAI, tb.SourceMCPClient} {
		t.Run(string(source), func(t *testing.T) {
			g := tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true,
				Scopes: []tb.Scope{tb.ScopeDraftsWrite}, Policy: tb.Policy{tb.GroupLocal: tb.DecisionAllow}}
			if source == tb.SourceMuxAI {
				g.Scopes = append(g.Scopes, muxai.ScopeAssistantDraftSave, muxai.ScopeAssistantDraftDelete)
			}
			p, err := b.Open(tb.Session{Source: source, ID: "draft-intent", Grant: g})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { b.Close(p) })
			setIntent := func(scope tb.Scope) {
				t.Helper()
				if err := b.SetIntent(p, []tb.Scope{tb.ScopeDraftsWrite, scope}); err != nil {
					t.Fatal(err)
				}
			}
			if source == tb.SourceMuxAI {
				setIntent(muxai.ScopeAssistantDraftSave)
			}
			save := map[string]any{"profile_id": store.GlobalProfile, "kind": "message", "body": "Synthetic draft"}
			r := propose(p, "mux.save_draft", save)
			if r.Error != nil {
				t.Fatalf("ordinary draft save failed: %+v", r.Error)
			}
			var draft struct {
				ID       string `json:"draft_id"`
				Revision int64  `json:"revision"`
			}
			if err := json.Unmarshal(r.Data, &draft); err != nil || draft.ID == "" || draft.Revision == 0 {
				t.Fatalf("missing saved draft result: %+v, %v", draft, err)
			}
			deleteArgs := map[string]any{"profile_id": store.GlobalProfile, "draft_id": draft.ID, "expected_revision": draft.Revision}
			if source == tb.SourceMuxAI {
				if out := propose(p, "mux.delete_draft", deleteArgs); out.Error == nil || out.Error.Class != tb.ErrApprovalRequired ||
					out.Error.MissingIntent != muxai.ScopeAssistantDraftDelete {
					t.Fatalf("saving authorized deletion: %+v", out)
				}
				setIntent(muxai.ScopeAssistantDraftDelete)
				if out := propose(p, "mux.save_draft", save); out.Error == nil || out.Error.Class != tb.ErrApprovalRequired ||
					out.Error.MissingIntent != muxai.ScopeAssistantDraftSave {
					t.Fatalf("deleting authorized another save: %+v", out)
				}
			}
			if out := propose(p, "mux.delete_draft", deleteArgs); out.Error != nil {
				t.Fatalf("authorized deletion of the exact draft failed: %+v", out.Error)
			}
		})
	}
}
