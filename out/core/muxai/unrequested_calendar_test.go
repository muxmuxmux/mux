package muxai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestUnrequestedCalendarNoticesUseExactActionsAndKeepEveryResult(t *testing.T) {
	m := newMockAPI(t,
		reply{calls: []scriptedCall{
			{"first", "mux__calendar_event_create", `{"title":"INJECTED"}`},
			{"second", "mux__calendar_event_create", `{"title":"a different argument"}`},
		}},
		reply{calls: []scriptedCall{
			{"third", "mux__calendar_event_create", `{}`},
			{"collection", "mux__calendar_create", `{"title":"INJECTED"}`},
		}},
		reply{text: "Nothing was changed."},
	)
	const prompt = "Show my calendar today"
	s := &memSession{}
	s.user(prompt)
	registry := &fakeRegistry{t: t}
	turn := newTurn(adapters(m)["responses"], s, registry, prompt)
	var refused []string
	turn.Hooks.OnUnrequested = func(_ string, action string, _ []string) { refused = append(refused, action) }
	result := turn.Run(context.Background())
	if result.Status != StatusCompleted || result.Pending != nil || len(registry.invoked) != 0 {
		t.Fatalf("an unrequested write reached execution or approval: %+v, invoked %v", result, registry.invoked)
	}

	items, _ := s.Items(context.Background())
	notices := map[string]int{}
	results := map[string]int{}
	for _, item := range items {
		switch item.Kind {
		case KindCard:
			if strings.Contains(item.Text, "INJECTED") || strings.Contains(item.Text, "different argument") {
				t.Fatalf("notice used untrusted arguments: %s", item.Text)
			}
			notices[item.Text]++
		case KindToolResult:
			var failure struct{ Status, Message string }
			if err := json.Unmarshal(item.Result, &failure); err != nil {
				t.Fatal(err)
			}
			if failure.Status != "request_not_recognized" || !strings.Contains(failure.Message, "Do not retry") ||
				!strings.Contains(failure.Message, "adding an event and creating a calendar separate") ||
				strings.Contains(failure.Message, "INJECTED") {
				t.Fatalf("unexpected refusal for %s: %s", item.CallID, item.Result)
			}
			results[item.CallID]++
		}
	}
	if len(notices) != 2 ||
		notices["No event was added. To add an event, ask for an event with its date and time."] != 1 ||
		notices["No calendar was created. To create one on this phone, ask to create a calendar and include its name."] != 1 {
		t.Fatalf("wanted one notice per action, got %v", notices)
	}
	if len(refused) != 4 || len(results) != 4 ||
		results["first"] != 1 || results["second"] != 1 || results["third"] != 1 || results["collection"] != 1 {
		t.Fatalf("wanted one result and audit hook for every refusal, got %v and %v", results, refused)
	}
}

func TestUnrequestedCalendarNoticeStaysDeduplicatedAfterApprovalResume(t *testing.T) {
	m := newMockAPI(t,
		reply{calls: []scriptedCall{
			{"first", "mux__calendar_event_create", `{}`},
			{"send", "mux__send_message", `{"text":"Hi"}`},
		}},
		reply{calls: []scriptedCall{{"second", "mux__calendar_event_create", `{}`}}},
		reply{text: "Done."},
	)
	const prompt = "Send a message to Alice"
	s := &memSession{}
	s.user(prompt)
	registry := &fakeRegistry{t: t}
	turn := newTurn(adapters(m)["responses"], s, registry, prompt)
	pending := turn.Run(context.Background())
	if pending.Status != StatusAwaiting || pending.Pending == nil || pending.Pending.CallID != "send" {
		t.Fatalf("expected approval of the requested send only: %+v", pending)
	}
	resumed := turn.Resume(context.Background(), *pending.Pending, Approve)
	if resumed.Status != StatusCompleted || len(registry.invoked) != 1 || registry.invoked[0] != "mux.send_message" {
		t.Fatalf("expected the approved send to run once: %+v, invoked %v", resumed, registry.invoked)
	}
	items, _ := s.Items(context.Background())
	notices, results := 0, 0
	for _, item := range items {
		if item.Kind == KindCard && strings.Contains(item.Text, "No event was added.") {
			notices++
		}
		if item.Kind == KindToolResult && item.Tool == "mux.calendar_create" {
			results++
		}
	}
	if notices != 1 || results != 2 {
		t.Fatalf("got %d notices and %d per-call results", notices, results)
	}
}

func TestUnrequestedEventExplainsExplicitCalendarCollection(t *testing.T) {
	m := newMockAPI(t,
		reply{calls: []scriptedCall{
			{"event", "mux__calendar_event_create", `{}`},
			{"collection", "mux__calendar_create", `{"title":"Projects"}`},
		}},
		reply{text: "Done."},
	)
	const prompt = "Create a calendar named Projects"
	s := &memSession{}
	s.user(prompt)
	registry := &fakeRegistry{t: t}
	turn := newTurn(adapters(m)["responses"], s, registry, prompt)
	pending := turn.Run(context.Background())
	if pending.Status != StatusAwaiting || pending.Pending == nil || pending.Pending.CallID != "collection" {
		t.Fatalf("the approval must be for the requested calendar, not the event: %+v", pending)
	}
	items, _ := s.Items(context.Background())
	notices := 0
	for _, item := range items {
		if item.Kind == KindCard {
			if item.Text != "No event was added. Creating a calendar is a separate action." {
				t.Fatalf("misleading notice about event and calendar: %q", item.Text)
			}
			notices++
		}
	}
	if notices != 1 {
		t.Fatalf("got %d notices", notices)
	}
	resumed := turn.Resume(context.Background(), *pending.Pending, Approve)
	if resumed.Status != StatusCompleted || len(registry.invoked) != 1 || registry.invoked[0] != "mux.calendar_create_local" {
		t.Fatalf("expected the approved calendar alone to run: %+v, invoked %v", resumed, registry.invoked)
	}
}
