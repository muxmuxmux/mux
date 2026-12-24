package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"most/core/muxai"
	"most/core/store"
	"most/core/toolbroker"
)

// A turn that outlasts the wait in forgetMuxAIChat ends after Core dropped its handle on the chat.
// It reports and records its end in the chat it ran in.
func TestMuxAITurnEndsInItsOwnChatAfterTheChatIsForgotten(t *testing.T) {
	c, events := newBareCore(t)
	h, err := c.muxAIHistory()
	if err != nil {
		t.Fatal(err)
	}
	turn := &muxai.Turn{Principal: muxai.Principal{Profile: store.EverythingProfile, TurnID: "turn_forgotten"}, Session: h}
	run := &muxAIRun{turnID: turn.Principal.TurnID, cancel: func() {}, done: make(chan struct{})}
	c.forgetMuxAIChat(h.ConvID)
	c.muxai.mu.Lock()
	c.muxai.running = run
	c.muxai.mu.Unlock()

	c.wireMuxAIHooks(turn)
	turn.Hooks.OnDelta("a_late", "late text")
	c.finishMuxAITurn(run, turn, toolbroker.Principal{}, muxai.Result{Status: muxai.StatusFailed, Err: errors.New("stopped late")})

	select {
	case <-run.done:
	default:
		t.Fatal("the run was not ended")
	}
	if c.muxAIBusy() {
		t.Fatal("the ended run still holds the running slot")
	}
	seen := func(kind string) bool {
		for _, e := range events() {
			if e["type"] == kind && e["conversation_id"] == float64(h.ConvID) && e["turn_id"] == turn.Principal.TurnID {
				return true
			}
		}
		return false
	}
	until(t, "the turn's events in its own chat", func() bool { return seen("muxai.delta") && seen("muxai.turn") })
	items, err := h.Items(c.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Kind != muxai.KindCard || items[0].Trust != muxai.TrustHostCard {
		t.Fatalf("the failure card in the turn's chat: %+v", items)
	}
}

// muxAILifecycleAwaitingApproval runs a turn up to its approval card and returns the chat, the
// scripted provider and the open approval.
func muxAILifecycleAwaitingApproval(t *testing.T) (c *Core, script *muxAIScript, convID int64, approvalID string) {
	t.Helper()
	c, _ = newBareCore(t)
	script = &muxAIScript{}
	srv := httptest.NewServer(http.HandlerFunc(script.serve))
	t.Cleanup(srv.Close)
	c.muxAIBroker().MustRegister(toolbroker.RegistryMux, toolbroker.Tool{Name: "mux.test_lifecycle_note", Group: toolbroker.GroupOrganize,
		Description: "Save a local note (test).", Scopes: []toolbroker.Scope{toolbroker.ScopeDraftsWrite},
		Approval: toolbroker.ApprovalAgent, Input: json.RawMessage(`{"type":"object"}`),
		Run: func(context.Context, *toolbroker.Call) (*toolbroker.Result, error) {
			return nil, toolbroker.Errorf(toolbroker.ErrUnsupported, "mcp only")
		},
		Prepare: func(_ context.Context, cl *toolbroker.Call) (*toolbroker.Review, error) {
			return &toolbroker.Review{Summary: "Save a draft for Alice", Detail: cl.Args}, nil
		},
		Execute: func(context.Context, *toolbroker.Call, *toolbroker.Review) (*toolbroker.Result, error) {
			return &toolbroker.Result{}, nil
		}})
	var opened struct {
		ConversationID int64 `json:"conversation_id"`
	}
	_ = json.Unmarshal(call(t, c, "muxai.open", nil), &opened)
	call(t, c, "muxai.add_endpoint", map[string]string{"base_url": srv.URL + "/v1", "model": "m", "key": "sk-test"})
	script.mu.Lock()
	script.replies = append(script.replies,
		sseCall("m", "c1", "mux__test_lifecycle_note", `{"profile_id":"everything","text":"See you at noon."}`))
	script.mu.Unlock()
	call(t, c, "channel.send", map[string]any{"conversation_id": opened.ConversationID,
		"text": "Draft a reply to Alice saying see you at noon", "profile_id": "everything"})
	until(t, "the approval card", func() bool {
		c.muxai.mu.Lock()
		defer c.muxai.mu.Unlock()
		for id := range c.muxai.pending {
			approvalID = id
		}
		return approvalID != "" && c.muxai.running == nil
	})
	return c, script, opened.ConversationID, approvalID
}

// Deleting an open approval card from the chat leaves nothing to mark as superseded. The next
// message still starts its turn.
func TestMuxAINextMessageStartsAfterItsApprovalCardWasDeleted(t *testing.T) {
	c, script, convID, approvalID := muxAILifecycleAwaitingApproval(t)
	c.muxai.mu.Lock()
	cardID := c.muxai.pending[approvalID].cardID
	c.muxai.mu.Unlock()
	if cardID == "" {
		t.Fatal("the approval has no card")
	}
	call(t, c, "channel.delete_for_me", map[string]any{"conversation_id": convID,
		"native_id": muxai.ConversationNativeID + "/" + cardID})

	script.mu.Lock()
	script.replies = append(script.replies, sseText("m", "Moving on."))
	script.mu.Unlock()
	call(t, c, "channel.send", map[string]any{"conversation_id": convID, "text": "Never mind", "profile_id": "everything"})
	until(t, "the reply to the next message", func() bool {
		items := muxAIItems(t, c)
		last := items[len(items)-1]
		return last.Kind == muxai.KindAssistant && last.Text == "Moving on."
	})
	c.muxai.mu.Lock()
	open := len(c.muxai.pending)
	c.muxai.mu.Unlock()
	if open != 0 {
		t.Fatalf("%d superseded approvals stay open", open)
	}
}

// Deleting the chat while an approval is open closes that turn's tool session and its composer text
// with the approval.
func TestMuxAIChatDeleteEndsTheSessionOfAnOpenApproval(t *testing.T) {
	c, _, convID, approvalID := muxAILifecycleAwaitingApproval(t)
	c.muxai.mu.Lock()
	pending := c.muxai.pending[approvalID]
	c.muxai.mu.Unlock()
	turnID := pending.turn.Principal.TurnID
	if _, ok := c.muxAITurnText(turnID); !ok {
		t.Fatal("the waiting turn has no composer text")
	}
	if err := c.muxAIBroker().SetIntent(pending.brokerP, nil); err != nil {
		t.Fatalf("the waiting turn's tool session: %v", err)
	}

	call(t, c, "chat.delete", map[string]any{"conversation_id": convID})

	c.muxai.mu.Lock()
	open := len(c.muxai.pending)
	_, egress := c.muxai.egress[turnID]
	c.muxai.mu.Unlock()
	if open != 0 || egress {
		t.Fatalf("after the delete: %d open approvals, egress kept %t", open, egress)
	}
	if _, ok := c.muxAITurnText(turnID); ok {
		t.Fatal("the deleted chat's turn keeps its composer text")
	}
	if err := c.muxAIBroker().SetIntent(pending.brokerP, nil); err == nil {
		t.Fatal("the deleted chat's turn keeps its tool session open")
	}
}

// API calls and background runs can reach the chat at the same moment after Core starts. They share
// one History, opened once.
func TestMuxAIHistoryOpensOnceForConcurrentCallers(t *testing.T) {
	c, _ := newBareCore(t)
	const callers = 8
	opened := make([]*muxai.History, callers)
	failed := make([]error, callers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			opened[i], failed[i] = c.muxAIHistory()
		}()
	}
	close(start)
	wg.Wait()
	for i := range callers {
		if failed[i] != nil {
			t.Fatal(failed[i])
		}
		if opened[i] == nil || opened[i] != opened[0] {
			t.Fatalf("caller %d opened its own History", i)
		}
	}
}
