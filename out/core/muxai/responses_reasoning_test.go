package muxai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestResponsesOnlyDisplaysTypedReasoningSummary(t *testing.T) {
	events := []string{
		`{"type":"response.reasoning_text.delta","item_id":"rs_1","output_index":0,"summary_index":0,"delta":"private thought"}`,
		`{"type":"response.reasoning_summary_text.delta","item_id":"rs_1","output_index":0,"summary_index":0,"delta":"Checked"}`,
		`{"type":"response.reasoning_summary_text.delta","item_id":"rs_1","output_index":0,"summary_index":0,"delta":" the source"}`,
		`{"type":"response.reasoning_summary_text.done","item_id":"rs_1","output_index":0,"summary_index":0,"text":"Checked the source"}`,
		`{"type":"response.reasoning_summary_text.delta","item_id":"rs_1","output_index":-1,"summary_index":0,"delta":"invalid index"}`,
		`{"type":"response.reasoning_summary_text.done","item_id":"rs_1","output_index":0,"summary_index":0,"text":5}`,
		`{"type":"response.reasoning_summary_part.done","item_id":"rs_1","output_index":0,"summary_index":1,"part":{"type":"reasoning_text","text":"wrong part"}}`,
		`{"type":"response.output_item.done","output_index":0,"item":{"type":"reasoning","encrypted_content":"opaque","content":[{"type":"reasoning_text","text":"raw thought"}],"summary":[{"type":"summary_text","text":"Checked the source"}]}}`,
		`{"type":"response.output_text.delta","delta":"Answer"}`,
		`{"type":"response.completed","response":{"model":"gpt-6.3-astra","output":[{"type":"reasoning","summary":[{"type":"summary_text","text":"Checked the source"}]}]}}`,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, event := range events {
			fmt.Fprintf(w, "data: %s\n\n", event)
		}
	}))
	defer server.Close()
	provider := &Responses{Endpoint: Endpoint{BaseURL: server.URL}}
	var summaries, text []string
	var complete bool
	err := provider.Stream(t.Context(), Request{ReasoningSummary: true}, func(event Event) {
		switch event.Type {
		case EventReasoningSummary:
			summaries = append(summaries, event.Text)
		case EventTextDelta:
			text = append(text, event.Text)
		case EventDone:
			complete = true
		}
	})
	if err != nil || !complete || !slices.Equal(text, []string{"Answer"}) ||
		!slices.Equal(summaries, []string{"Checked", "Checked the source"}) {
		t.Fatalf("stream: %v, %t, %q, %q", err, complete, text, summaries)
	}
}

func TestMuxAIReasoningSummaryPrecedesToolsAndStaysOutOfReplay(t *testing.T) {
	var requests []string
	var requestMu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		requestMu.Lock()
		requests = append(requests, string(body))
		first := len(requests) == 1
		requestMu.Unlock()
		if first {
			fmt.Fprintln(w, `data: {"type":"response.output_item.done","item":{"type":"function_call","call_id":"c1","name":"mux__echo","arguments":"{}"}}`)
			fmt.Fprintln(w)
			fmt.Fprintln(w, `data: {"type":"response.completed","response":{"model":"gpt-6.3-astra","output":[{"type":"reasoning","summary":[{"type":"summary_text","text":"First display"}]}]}}`)
			fmt.Fprintln(w)
		} else {
			fmt.Fprintln(w, `data: {"type":"response.reasoning_summary_text.done","item_id":"rs_2","output_index":0,"summary_index":0,"text":"Second display"}`)
			fmt.Fprintln(w)
			fmt.Fprintln(w, `data: {"type":"response.output_text.delta","delta":"Done"}`)
			fmt.Fprintln(w)
			fmt.Fprintln(w, `data: {"type":"response.completed","response":{"model":"gpt-6.3-astra"}}`)
			fmt.Fprintln(w)
		}
	}))
	defer server.Close()
	provider := &Responses{Label: "fixture", Endpoint: Endpoint{BaseURL: server.URL, RequestReasoningSummary: true}}
	session := &memSession{}
	session.user("Echo my fixture.")
	reg := &fakeRegistry{t: t}
	turn := newTurn(provider, session, reg, "Echo my fixture.")
	turn.Model = "gpt-6.3-astra"
	var notifications []Item
	turn.Hooks.OnReasoningSummary = func(id, text string) {
		notifications = append(notifications, Item{ID: id, Text: text})
	}
	if result := turn.Run(t.Context()); result.Status != StatusCompleted {
		t.Fatalf("run: %+v", result)
	}
	items, err := session.Items(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []Kind{KindUser, KindReasoningSummary, KindToolCall, KindToolResult, KindReasoningSummary, KindAssistant}
	var kinds []Kind
	for _, it := range items {
		kinds = append(kinds, it.Kind)
	}
	if !slices.Equal(kinds, want) || len(notifications) != 2 ||
		notifications[0].ID != items[1].ID || notifications[1].ID != items[4].ID ||
		items[1].ID == items[4].ID || !slices.Equal(reg.invoked, []string{"mux.echo"}) {
		t.Fatalf("history: %+v; summaries: %+v; tools: %v", kinds, notifications, reg.invoked)
	}
	requestMu.Lock()
	defer requestMu.Unlock()
	if len(requests) != 2 || !strings.Contains(requests[0], `"reasoning":{"summary":"auto"}`) ||
		strings.Contains(requests[1], "First display") || strings.Contains(requests[1], items[1].ID) {
		t.Fatal("expected a supported request option and presentation-only replay")
	}
}

func TestMuxAIRequestSummaryRequiresSupportedPublicModel(t *testing.T) {
	req := Request{Model: "gpt-6.3-astra", ReasoningSummary: true}
	generic := &Responses{Endpoint: Endpoint{SubscriptionPreview: true}}
	if _, ok := generic.body(req)["reasoning"]; ok {
		t.Fatal("subscription preview received a summary option")
	}
	public := &Responses{Endpoint: Endpoint{RequestReasoningSummary: true}}
	req.Model = "fixture-non-reasoning"
	if _, ok := public.body(req)["reasoning"]; ok {
		t.Fatal("unsupported model received a summary option")
	}
	req.Model = "gpt-6.3-astra"
	req.ReasoningSummary = false
	if _, ok := public.body(req)["reasoning"]; ok {
		t.Fatal("background call received a summary option")
	}
}
