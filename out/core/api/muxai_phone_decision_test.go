package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"most/core/muxai"
)

// TestMuxAIPhoneCardDecidedDuringAnotherTurnResumesAfterIt pins that a native card decided while
// another turn holds the running slot still resumes its own turn once that turn ends. The card is
// gone after the tap, so a dropped decision could not be given again.
func TestMuxAIPhoneCardDecidedDuringAnotherTurnResumesAfterIt(t *testing.T) {
	c, events := newBareCore(t)
	script := &muxAIScript{}
	srv := httptest.NewServer(http.HandlerFunc(script.serve))
	defer srv.Close()
	var opened struct {
		ConversationID int64 `json:"conversation_id"`
	}
	_ = json.Unmarshal(call(t, c, "muxai.open", nil), &opened)
	call(t, c, "muxai.add_endpoint", map[string]string{"label": "ExampleAI", "base_url": srv.URL + "/v1", "model": "example-1", "key": "sk-test"})
	call(t, c, "phonetools.host.capabilities", map[string]any{"tools": []string{"phone.location.current"}})
	call(t, c, "phonetools.host.state", map[string]any{"visible": true, "unlocked": true})
	call(t, c, "approval.policy.set", map[string]any{"group": "phone", "decision": "ask"})
	script.replies = append(script.replies,
		sseCall("example-1", "c1", "phone__location__current", `{}`),
		sseText("example-1", "You are near the office."))
	call(t, c, "channel.send", map[string]any{"conversation_id": opened.ConversationID, "text": "Where am I right now?", "profile_id": "everything"})

	find := func(typ string) map[string]any {
		for _, e := range events() {
			if e["type"] == typ {
				return e
			}
		}
		return nil
	}
	until(t, "the native approval card", func() bool { return find("phone.approval") != nil })
	until(t, "the turn to wait on the card", func() bool {
		c.muxai.mu.Lock()
		defer c.muxai.mu.Unlock()
		return len(c.muxai.pending) == 1 && c.muxai.running == nil
	})

	// Another turn, such as one in a Matter thread, takes the running slot before the tap.
	other := &muxAIRun{turnID: "t_other", cancel: func() {}, done: make(chan struct{})}
	c.muxai.mu.Lock()
	c.muxai.running = other
	c.muxai.mu.Unlock()
	var decided struct {
		Accepted bool `json:"accepted"`
	}
	_ = json.Unmarshal(call(t, c, "phonetools.approval.decide",
		map[string]any{"proposal_id": find("phone.approval")["proposal_id"], "approve": true}), &decided)
	if !decided.Accepted {
		t.Fatal("the device did not take the decision")
	}
	if find("phone.request") != nil {
		t.Fatal("the waiting turn resumed while another turn was running")
	}

	c.endMuxAIRun(other)
	until(t, "the device request after the other turn ended", func() bool { return find("phone.request") != nil })
	call(t, c, "phonetools.host.complete", map[string]any{"request_id": find("phone.request")["request_id"], "outcome": "ok",
		"result": json.RawMessage(`{"precision":"approximate","accuracy_m":3000,"fix_age_ms":400,"latitude":45.42153,"longitude":-75.69719}`)})
	until(t, "the reply", func() bool {
		items := muxAIItems(t, c)
		return items[len(items)-1].Kind == muxai.KindAssistant
	})
	c.muxai.mu.Lock()
	left := len(c.muxai.pending)
	c.muxai.mu.Unlock()
	if left != 0 {
		t.Fatalf("%d approvals still pending after the decision resumed its turn", left)
	}
}
