package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"most/core/muxai"
)

func TestAnalyzerManagedEvalClassifiesStreamAndValidatorSeparately(t *testing.T) {
	const answer = `[{"ref":1,"decision":"noop"}]`
	const scenario = `{"version":"mux.analyzer-eval.v1","template":"analyzer.unbound.v2","sources":[{"ref":1,"excerpt":"A fictional informational message."}]}`
	complete := func(text string) map[string]any {
		return map[string]any{"type": "response.completed", "response": map[string]any{
			"model": "fixture-model",
			"output": []any{
				map[string]any{"type": "reasoning", "summary": []any{}},
				map[string]any{"type": "message", "role": "assistant", "content": []any{
					map[string]any{"type": "output_text", "text": text},
				}},
			},
		}}
	}
	delta := func(content int, text string) map[string]any {
		return map[string]any{"type": "response.output_text.delta", "output_index": 1, "content_index": content, "delta": text}
	}
	done := func(text string) map[string]any {
		return map[string]any{"type": "response.output_text.done", "output_index": 1, "content_index": 0, "text": text}
	}
	tests := []struct {
		name, outcome, path, detail string
		frames                      []map[string]any
	}{
		{"completed", "validated", "responses_completed_text_verified", "",
			[]map[string]any{delta(0, answer[:10]), delta(0, answer[10:]), done(answer), complete(answer)}},
		{"markdown", "rejected", "responses_completed_text_verified", "markdown_fence",
			[]map[string]any{delta(0, "```json\n"+answer+"\n```"), complete("```json\n" + answer + "\n```")}},
		{"complete_with_truncated_array", "rejected", "responses_completed_text_verified", "incomplete_json_array",
			[]map[string]any{delta(0, answer[:10]), complete(answer[:10])}},
		{"incomplete_response", "failed", "responses_unverified", "response_incomplete",
			[]map[string]any{delta(0, answer[:10]), {"type": "response.incomplete"}}},
		{"multiple", "rejected", "responses_unverified", "multiple_text_sections",
			[]map[string]any{delta(0, answer[:10]), delta(1, answer[10:]), complete(answer)}},
		{"different_final_text", "rejected", "responses_unverified", "stream_text_mismatch",
			[]map[string]any{delta(0, answer), done(answer), complete("different fictional text")}},
		{"only_final_text", "rejected", "responses_unverified", "text_missing_from_deltas",
			[]map[string]any{complete(answer)}},
		{"missing_path", "rejected", "responses_unverified", "missing_text_path",
			[]map[string]any{{"type": "response.output_text.delta", "delta": answer}, complete(answer)}},
		{"deltas_only", "validated", "responses_deltas_only", "",
			[]map[string]any{delta(0, answer), {"type": "response.completed", "response": map[string]any{"model": "fixture-model"}}}},
		{"refusal", "rejected", "responses_unverified", "provider_refusal",
			[]map[string]any{{"type": "response.refusal.done", "refusal": "private-fictional-sentinel"}, complete(answer)}},
		{"unexpected_hosted_action", "rejected", "responses_unverified", "unexpected_tool_action",
			[]map[string]any{{"type": "response.output_item.added", "item": map[string]any{
				"type": "web_search_call", "payload": "private-fictional-sentinel",
			}}, delta(0, answer), complete(answer)}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var sse strings.Builder
			for _, frame := range test.frames {
				wire, err := json.Marshal(frame)
				if err != nil {
					t.Fatal(err)
				}
				sse.WriteString("data: " + string(wire) + "\n\n")
			}
			backend := &muxai.Responses{Endpoint: muxai.Endpoint{
				BaseURL: "https://provider.example.invalid/v1", SubscriptionPreview: true,
				Client: &http.Client{Transport: analyzerEvalTransport(func(req *http.Request) (*http.Response, error) {
					var body map[string]json.RawMessage
					if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
						t.Fatal(err)
					}
					if string(body["store"]) != "false" || string(body["stream"]) != "true" ||
						body["tools"] != nil || body["text"] != nil || body["max_output_tokens"] != nil {
						t.Fatalf("unexpected managed Responses envelope keys")
					}
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(sse.String()))}, nil
				})},
			}}
			result, err := replayAnalyzerEval(t.Context(), strings.NewReader(scenario), backend, "fixture-model", nil, analyzerEvalReplayOptions{managed: true})
			if (err == nil) != (test.outcome == "validated") || result.Outcome != test.outcome ||
				result.ResponsePath != test.path || result.FailureDetail != test.detail {
				t.Fatalf("got %+v, %v", result, err)
			}
			wire, err := json.Marshal(result)
			if err != nil || strings.Contains(string(wire), "private-fictional-sentinel") {
				t.Fatalf("diagnostics exposed a response value")
			}
		})
	}
}

type analyzerEvalTransport func(*http.Request) (*http.Response, error)

func (f analyzerEvalTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestAnalyzerManagedEvalReportsFixedRowValidation(t *testing.T) {
	const scenario = `{"version":"mux.analyzer-eval.v1","template":"analyzer.unbound.v2","sources":[{"ref":1,"excerpt":"Fictional row."},{"ref":2,"excerpt":"Another fictional row.","target":{"followup_id":1,"revision":1}}]}`
	const noop = `{"ref":1,"decision":"noop"}`
	const targetNoop = `{"ref":2,"decision":"noop"}`
	tests := []struct{ raw, issue string }{
		{`[` + noop + `]`, "row_count_mismatch"},
		{`[` + noop + `,` + noop + `]`, "duplicate_row_ref"},
		{`[` + noop + `,{"ref":3,"decision":"noop"}]`, "unexpected_row_ref"},
		{`[` + noop + `,{"ref":2,"decision":"action-fictional"}]`, "unknown_decision"},
		{`[` + noop + `,{"ref":2,"decision":"update","followup_id":1,"revision":1,"progress":"Fictional"}]`, "missing_required_field"},
		{`[` + noop + `,{"ref":2,"decision":"noop","private-fictional-sentinel":true}]`, "unknown_row_field"},
		{`[` + noop + `,{"ref":2,"decision":"noop","ref":2}]`, "duplicate_row_field"},
		{`[` + noop + `,{"ref":2,"decision":null}]`, "invalid_row_field_type"},
		{`[` + noop + `,{"ref":2,"decision":"noop","title":"Fictional"}]`, "disallowed_decision_field"},
		{`[` + noop + `,{"ref":2,"decision":"review","title":" "}]`, "invalid_row_field_value"},
		{`[` + noop + `,{"ref":2,"decision":"create","title":"Duplicate"}]`, "decision_disallowed_for_row"},
		{`[` + noop + `,{"ref":2,"decision":"update","followup_id":1,"revision":2,"progress":"Fictional","next_action":"Verify"}]`, "target_revision_mismatch"},
		{`[` + noop + `,` + targetNoop + `] []`, "trailing_output"},
	}
	for _, test := range tests {
		t.Run(test.issue, func(t *testing.T) {
			result, err := replayAnalyzerEval(t.Context(), strings.NewReader(scenario), nil, "", strings.NewReader(test.raw), analyzerEvalReplayOptions{managed: true})
			if err == nil || result.FailureDetail != test.issue || result.Outcome != "rejected" {
				t.Fatalf("got %+v, %v", result, err)
			}
			ordinary, ordinaryErr := ReplayAnalyzerEval(t.Context(), strings.NewReader(scenario), nil, "", strings.NewReader(test.raw))
			if !errors.Is(ordinaryErr, err) || ordinary.FailureDetail != "" {
				t.Fatalf("ordinary validator changed or exposed managed detail")
			}
		})
	}
	result, err := replayAnalyzerEval(t.Context(), strings.NewReader(scenario), nil, "",
		strings.NewReader(`[`+targetNoop+`,`+noop+`]`), analyzerEvalReplayOptions{managed: true})
	if err != nil || !result.RowsReordered || len(result.DecisionsByRow) != 2 {
		t.Fatalf("valid shuffled rows were lost: %+v, %v", result, err)
	}
}

func TestAnalyzerManagedEvalFramingChangesOnlyResponsesInstructions(t *testing.T) {
	const scenario = `{"version":"mux.analyzer-eval.v1","template":"analyzer.unbound.v2","sources":[{"ref":1,"excerpt":"A fictional informational message."}]}`
	const text = `[{"ref":1,"decision":"noop"}]`
	type requestBody struct {
		Model        string          `json:"model"`
		Input        json.RawMessage `json:"input"`
		Instructions string          `json:"instructions"`
		Tools        json.RawMessage `json:"tools"`
		Format       json.RawMessage `json:"text"`
		Store        bool            `json:"store"`
		Stream       bool            `json:"stream"`
	}
	var requests []requestBody
	backend := &muxai.Responses{Endpoint: muxai.Endpoint{
		BaseURL: "https://provider.example.invalid/v1", SubscriptionPreview: true,
		Client: &http.Client{Transport: analyzerEvalTransport(func(req *http.Request) (*http.Response, error) {
			var body requestBody
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			requests = append(requests, body)
			wire, err := json.Marshal(map[string]any{"type": "response.output_text.delta",
				"output_index": 0, "content_index": 0, "delta": text})
			if err != nil {
				t.Fatal(err)
			}
			sse := "data: " + string(wire) + "\n\ndata: {\"type\":\"response.completed\",\"response\":{\"model\":\"fixture-model\"}}\n\n"
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(sse))}, nil
		})},
	}}
	original, err := replayAnalyzerEval(t.Context(), strings.NewReader(scenario), backend, "fixture-model", nil, analyzerEvalReplayOptions{managed: true})
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := replayAnalyzerEval(t.Context(), strings.NewReader(scenario), backend, "fixture-model", nil,
		analyzerEvalReplayOptions{managed: true, framing: analyzerEvalRawArrayFraming})
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 2 || original.PromptSHA256 != candidate.PromptSHA256 ||
		original.Framing != "" || candidate.Framing != analyzerEvalRawArrayFraming {
		t.Fatalf("replay provenance changed or failed: original %+v, candidate %+v", original, candidate)
	}
	if requests[0].Instructions != "" || requests[1].Instructions != analyzerEvalRawArrayInstruction ||
		string(requests[0].Input) != string(requests[1].Input) {
		t.Fatal("expected only the transport instructions to change")
	}
	for _, req := range requests {
		if req.Model != "fixture-model" || req.Tools != nil || req.Format != nil || req.Store || !req.Stream {
			t.Fatal("the managed eval changed a provider capability or request target")
		}
	}
	if _, err := replayAnalyzerEval(t.Context(), strings.NewReader(scenario), backend, "fixture-model", nil,
		analyzerEvalReplayOptions{managed: true, framing: "unrecognized"}); err == nil || len(requests) != 2 {
		t.Fatal("unsupported framing reached the provider")
	}
}
