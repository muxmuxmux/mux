package muxai

import (
	"context"
	"encoding/json"
	"testing"

	"most/core/toolbroker"
)

func TestBrokerProfileInjectionPreservesExactArguments(t *testing.T) {
	const tool = "mux.search_email"
	registry := &BrokerRegistry{Profile: "turn-profile", profiled: map[string]bool{tool: true}}
	args, err := registry.withProfile(tool, json.RawMessage(`{"profile_id":"model-profile","ids":[9007199254740993]}`))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		ProfileID string  `json:"profile_id"`
		IDs       []int64 `json:"ids"`
	}
	if err := json.Unmarshal(args, &got); err != nil || got.ProfileID != "turn-profile" ||
		len(got.IDs) != 1 || got.IDs[0] != 9007199254740993 {
		t.Fatalf("injected arguments %s: %v", args, err)
	}
	args, err = registry.withProfile(tool, nil)
	if err != nil || string(args) != `{"profile_id":"turn-profile"}` {
		t.Fatalf("omitted args = %s: %v", args, err)
	}
}

func TestBrokerRejectsInvalidArgumentsBeforeInvocationOrReview(t *testing.T) {
	const tool = "mux.search_email"
	ctx := context.Background()
	registry := &BrokerRegistry{Profile: "turn-profile", profiled: map[string]bool{tool: true}}
	for _, raw := range []string{`[]`, ` "text" `, `null`, `{"id":`, `{} {}`} {
		t.Run(raw, func(t *testing.T) {
			args := json.RawMessage(raw)
			for _, approval := range []*ApprovalRef{nil, {ID: "fixture-approval"}} {
				got, err := registry.Invoke(ctx, Principal{}, tool, args, approval)
				if err != nil || got.ErrorClass != string(toolbroker.ErrInvalidArgument) || got.Pending != nil {
					t.Fatalf("invalid invocation = %+v: %v", got, err)
				}
			}
			_, err := registry.Propose(ctx, Principal{}, tool, args)
			if typed := toolbroker.AsError(err); typed == nil || typed.Class != toolbroker.ErrInvalidArgument {
				t.Fatalf("invalid proposal = %v", err)
			}
		})
	}
}

func TestTurnRejectsMalformedCallsAndContinuesValidCalls(t *testing.T) {
	for name := range adapters(newMockAPI(t)) {
		t.Run(name, func(t *testing.T) {
			m := newMockAPI(t,
				reply{calls: []scriptedCall{
					{"valid1", "mux__echo", `{"text":"one"}`},
					{"bad_read", "mux__echo", `{"text":`},
					{"valid2", "mux__echo", `{"text":"two"}`},
					{"bad_write", "mux__send_email", `[]`},
					{"bad_null", "mux__echo", `null`},
				}},
				reply{text: "Done"},
			)
			ctx := context.Background()
			s := &memSession{}
			prompt := "Reply to Alice by email."
			s.user(prompt)
			registry := &fakeRegistry{t: t}
			result := newTurn(adapters(m)[name], s, registry, prompt).Run(ctx)
			if result.Status != StatusCompleted || result.Pending != nil || len(registry.invoked) != 2 {
				t.Fatalf("result = %+v, calls = %v", result, registry.invoked)
			}
			items, _ := s.Items(ctx)
			invalidResults := 0
			for _, item := range items {
				switch item.CallID {
				case "bad_read", "bad_write", "bad_null":
					if item.Kind == KindToolCall && string(item.Args) != "null" {
						t.Errorf("malformed arguments stored in a call: %s", item.Args)
					}
					if item.Kind == KindToolResult && item.IsError && string(item.Result) == `{"status":"invalid_argument"}` {
						invalidResults++
					}
				}
			}
			if invalidResults != 3 {
				t.Fatalf("invalid argument results = %d", invalidResults)
			}
		})
	}
}
