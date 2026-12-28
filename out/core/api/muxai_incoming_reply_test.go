package api

import (
	"context"
	"encoding/json"
	"testing"

	"most/core/muxai"
	"most/core/store"
	"most/core/toolbroker"
)

func TestIncomingReplyToolDoesNotOfferForegroundOrOtherBatchSources(t *testing.T) {
	f := newMCPFixture(t)
	ctx := f.c.ctx
	r := incomingReplyRegistry{core: f.c, batch: store.AnalyzerBatch{Profile: store.GlobalProfile},
		turn: "fixture-turn", account: "fixture-provider", refs: []store.AnalyzerRef{{ItemID: 24, ConversationID: 12}},
		validate: func(_ context.Context) error { return nil }}
	p := muxai.Principal{Profile: store.GlobalProfile, TurnID: r.turn, Account: r.account, Epoch: 1, Background: true,
		Intent: muxai.IntentScope{Actions: map[string]bool{incomingReplyIntent: true}}}
	if tools, err := r.List(ctx, p); err != nil || len(tools) != 1 || tools[0].Name != incomingReplyTool {
		t.Fatalf("incoming catalog: %v, %v", tools, err)
	}
	foreground := p
	foreground.Background = false
	if tools, err := r.List(ctx, foreground); err != nil || len(tools) != 0 {
		t.Fatalf("foreground catalog: %v, %v", tools, err)
	}
	for _, raw := range []string{
		`{"conversation_id":12,"item_id":25,"text":"Thanks for checking."}`,
		`{"conversation_id":13,"item_id":24,"text":"Thanks for checking."}`,
	} {
		result, err := r.Invoke(ctx, p, incomingReplyTool, json.RawMessage(raw), nil)
		if err != nil || result.ErrorClass != string(toolbroker.ErrDenied) || len(r.queued) != 0 {
			t.Fatalf("guessed source staged a reply: %v, %v", result.ErrorClass, err)
		}
	}
}
