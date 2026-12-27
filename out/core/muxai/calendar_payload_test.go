package muxai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCalendarProviderNamesKeepCallAndHistoryIdentity(t *testing.T) {
	const event = "mux.calendar_create"
	const calendar = "mux.calendar_create_local"
	const eventWire = "mux__calendar_event_create"
	const calendarWire = "mux__calendar_create"
	const eventArgs = `{"calendar_ref":"account|7","title":"Review","start":"2026-12-12T09:00:00-05:00","end":"2026-12-12T09:30:00-05:00","timezone":"America/Toronto"}`
	const calendarArgs = `{"title":"Projects"}`
	const schema = `{"type":"object","properties":{"title":{"type":"string"}}}`
	for _, name := range []string{"responses", "chat_completions"} {
		t.Run(name, func(t *testing.T) {
			api := newMockAPI(t, reply{calls: []scriptedCall{
				{"new-event", eventWire, eventArgs},
				{"new-calendar", calendarWire, calendarArgs},
			}})
			tools, _ := wireTools([]ToolDescriptor{
				{Name: event, Schema: json.RawMessage(schema)},
				{Name: calendar, Schema: json.RawMessage(schema)},
			})
			req := Request{Model: "fixture", Tools: tools, Items: []Item{
				{Kind: KindToolCall, CallID: "old-event", Tool: event, Args: json.RawMessage(eventArgs)},
				{Kind: KindToolResult, CallID: "old-event", Tool: event},
				{Kind: KindToolCall, CallID: "old-calendar", Tool: calendar, Args: json.RawMessage(calendarArgs)},
				{Kind: KindToolResult, CallID: "old-calendar", Tool: calendar},
			}}
			var calls []Event
			if err := adapters(api)[name].Stream(context.Background(), req, func(e Event) {
				if e.Type == EventToolCall {
					calls = append(calls, e)
				}
			}); err != nil {
				t.Fatal(err)
			}
			if len(calls) != 2 || calls[0].Tool != event || string(calls[0].Args) != eventArgs ||
				calls[1].Tool != calendar || string(calls[1].Args) != calendarArgs {
				t.Fatalf("wrong canonical calls: %+v", calls)
			}
			bodies := api.requests()
			if len(bodies) != 1 {
				t.Fatalf("requests = %d, want one", len(bodies))
			}
			body, err := json.Marshal(bodies[0])
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(string(body), `"name":"`+eventWire+`"`) != 2 ||
				strings.Count(string(body), `"name":"`+calendarWire+`"`) != 2 ||
				strings.Contains(string(body), `"name":"mux__calendar_create_local"`) {
				t.Fatalf("catalog and old call records did not use the current provider names: %s", body)
			}
		})
	}
}

func TestCalendarLegacyPendingApprovalKeepsItsEventIdentity(t *testing.T) {
	const eventTool = "mux.calendar_create"
	const prompt = "Create a calendar event called Project review"
	ctx := context.Background()
	provider := newMockAPI(t, reply{text: "Done."})
	session := &memSession{}
	session.user(prompt)
	args := json.RawMessage(`{"title":"Project review","calendar_ref":"account|7"}`)
	if err := session.Append(ctx, Item{Kind: KindToolCall, CallID: "existing-call", Tool: eventTool, Args: args}); err != nil {
		t.Fatal(err)
	}
	registry := &fakeRegistry{t: t}
	turn := newTurn(adapters(provider)["responses"], session, registry, prompt)
	approval := Approval{ID: "existing-approval", CallID: "existing-call", Tool: eventTool,
		ArgsHash: ArgsHash(args), TurnID: turn.Principal.TurnID, Profile: turn.Principal.Profile,
		Account: turn.Principal.Account, Epoch: turn.Principal.Epoch, ExpiresAt: time.Now().Add(time.Minute)}
	result := turn.Resume(ctx, approval, Approve)
	if result.Status != StatusCompleted || len(registry.invoked) != 1 || registry.invoked[0] != eventTool {
		t.Fatalf("expected the original event call to run once: %+v, calls %v", result, registry.invoked)
	}
	if item := session.last(KindToolResult); item == nil || item.Tool != eventTool || item.CallID != approval.CallID || item.IsError {
		t.Fatalf("the result did not match the prior event: %+v", item)
	}
}
