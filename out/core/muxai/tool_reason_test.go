package muxai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestToolReasonStaysOutOfInvocationAndReplay(t *testing.T) {
	for name := range adapters(newMockAPI(t)) {
		t.Run(name, func(t *testing.T) {
			const reason = "Tell Alice to wait for me."
			m := newMockAPI(t,
				reply{calls: []scriptedCall{
					{"known", "mux__echo", `{"text":"ping","reason":"` + reason + `"}`},
					{"rejected", "mux__missing", `{"reason":"Check the fixture."}`},
				}},
				reply{text: "Done"},
			)
			s := &memSession{}
			s.user("Echo ping")
			turn := newTurn(adapters(m)[name], s, &fakeRegistry{t: t, read: func(args json.RawMessage) ToolResult {
				if string(args) != `{"text":"ping"}` {
					t.Errorf("execution arguments = %s", args)
				}
				return ToolResult{Data: args}
			}}, "Echo ping")
			if r := turn.Run(context.Background()); r.Status != StatusCompleted {
				t.Fatal(r.Err)
			}
			items, _ := s.Items(context.Background())
			got := map[string]string{}
			for _, it := range items {
				if it.Kind == KindToolCall {
					got[it.CallID] = it.Reason
				}
			}
			if got["known"] != reason || got["rejected"] != "Check the fixture." {
				t.Fatalf("call reasons = %#v", got)
			}
			reqs := m.requests()
			first, _ := json.Marshal(reqs[0])
			second, _ := json.Marshal(reqs[1])
			if !strings.Contains(string(first), `"reason"`) || strings.Contains(string(second), reason) {
				t.Fatal("missing provider reason field or private reason replayed")
			}
		})
	}
}

func TestToolReasonSeparatesInvalidTextWithoutChangingPayload(t *testing.T) {
	for _, raw := range []string{`{"reason":"one\ntwo","a":1}`, `{"reason":{"secret":true},"a":1}`, `{"reason":"\u202eunsafe","a":1}`} {
		args, got := splitToolReason(json.RawMessage(raw))
		if string(args) != `{"a":1}` || got != "" {
			t.Fatalf("invalid reason: %s %q", args, got)
		}
	}
	original := json.RawMessage(`{"type":"object","properties":{"reason":{"type":"number"}}}`)
	got, added := toolReasonSchema(original)
	if added || string(got) != string(original) {
		t.Fatal("schema with an existing semantic reason was changed")
	}
}
