package muxai

import (
	"context"
	"encoding/json"
	"testing"
)

type cancelWriteSession struct{ memSession }

func (s *cancelWriteSession) Append(ctx context.Context, item Item) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.memSession.Append(ctx, item)
}

type cancelWriteRegistry struct {
	cancel       context.CancelFunc
	autoApproved bool
	calls        int
	result       ToolResult
}

func (r *cancelWriteRegistry) List(context.Context, Principal) ([]ToolDescriptor, error) {
	return []ToolDescriptor{{
		Name: "mux.calendar_create", Description: "Create a calendar event.", Class: ClassWrite,
		Schema: json.RawMessage(`{"type":"object"}`), Action: "calendar.create", AutoApproved: r.autoApproved,
	}}, nil
}

func (r *cancelWriteRegistry) Invoke(_ context.Context, _ Principal, _ string, _ json.RawMessage, _ *ApprovalRef) (ToolResult, error) {
	r.calls++
	r.cancel()
	return r.result, nil
}

func TestCancelledCalendarTurnPreservesItsDispatchedWriteResult(t *testing.T) {
	for _, name := range []string{"Allow", "Approve"} {
		t.Run(name, func(t *testing.T) {
			for _, status := range []string{"unknown", "created"} {
				t.Run(status, func(t *testing.T) {
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					data := json.RawMessage(`{"data":{"status":"` + status + `"}}`)
					registry := &cancelWriteRegistry{cancel: cancel, autoApproved: name == "Allow", result: ToolResult{Data: data}}
					m := newMockAPI(t, reply{calls: []scriptedCall{
						{"calendar", "mux__calendar_event_create", `{"title":"Fixture event"}`},
						{"after", "mux__calendar_event_create", `{"title":"Second fixture event"}`},
					}})
					session := &cancelWriteSession{}
					const prompt = "Schedule an event at noon."
					session.user(prompt)
					turn := newTurn(adapters(m)["responses"], session, registry, prompt)
					result := turn.Run(ctx)
					if name == "Approve" {
						if result.Status != StatusAwaiting || result.Pending == nil || registry.calls != 0 {
							t.Fatalf("expected review before the write: %+v", result)
						}
						result = turn.Resume(ctx, *result.Pending, Approve)
					}
					if result.Status != StatusCancelled || registry.calls != 1 || len(m.requests()) != 1 {
						t.Fatalf("result = %+v, writes = %d, requests = %d", result, registry.calls, len(m.requests()))
					}
					items, _ := session.Items(context.Background())
					if len(openCalls(items)) != 0 {
						t.Fatalf("cancelled turn left open calls: %+v", items)
					}
					receipts := make(map[string]Item)
					for _, item := range items {
						if item.Kind == KindToolResult {
							receipts[item.CallID] = item
						}
					}
					if it := receipts["calendar"]; it.Synthetic || it.IsError || string(it.Result) != string(data) {
						t.Errorf("lost the provider outcome for the dispatched call: %+v", it)
					}
					if it := receipts["after"]; !it.Synthetic || !it.IsError {
						t.Errorf("later call did not end without dispatch: %+v", it)
					}
				})
			}
		})
	}
}
