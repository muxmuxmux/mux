package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"most/core/muxai"
)

func TestAnalyzerEvalSelectionAndReplay(t *testing.T) {
	preview := analyzerEvalPreview{Revision: "preview", Model: string(AnalyzerModelGranite33),
		Sources: []analyzerCandidate{
			{Ref: 32, Excerpt: "Please send the revised deck on Friday."},
			{Ref: 94, Excerpt: "Unused source text"},
			{Ref: 105, Excerpt: "The booking is still pending.", Target: &analyzerTarget{ID: 511, Revision: 25}},
		},
		Context: []analyzerSummaryCandidate{{ID: 511, Title: "Booking", Summary: "Waiting for Alice"}},
	}
	if _, err := exportAnalyzerEval(preview, "stale", []int64{32}, false); err == nil {
		t.Fatal("stale selection accepted")
	}
	if _, err := exportAnalyzerEval(preview, preview.Revision, []int64{32, 32}, false); err == nil {
		t.Fatal("duplicate selection accepted")
	}
	scenario, err := exportAnalyzerEval(preview, preview.Revision, []int64{105, 32}, true)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(scenario)
	if err != nil {
		t.Fatal(err)
	}
	wire := string(encoded)
	for _, needle := range []string{"Unused source", "511", "105"} {
		if strings.Contains(wire, needle) {
			t.Fatalf("source-only value %q escaped the export", needle)
		}
	}
	backend := analyzerEvalFake{run: func(req muxai.Request, emit func(muxai.Event)) {
		expected, err := renderUnboundAnalyzerPrompt(scenario.Sources, scenario.Context)
		if err != nil || req.Model != "fixture-model" || req.MaxOutput != analyzerOutputTokenLimit ||
			len(req.Tools) != 0 || len(req.Items) != 1 || req.Items[0].Text != expected {
			t.Fatal("replay did not reuse the exact renderer or disclosed unexpected model capabilities")
		}
		emit(muxai.Event{Type: muxai.EventTextDelta, Text: `[{"ref":1,"decision":"noop"},{"ref":2,"decision":"update","followup_id":1,"revision":1,"progress":"Still pending","next_action":"Await a reply"}]`})
		emit(muxai.Event{Type: muxai.EventDone, Model: "served-fixture"})
	}}
	result, err := ReplayAnalyzerEval(t.Context(), strings.NewReader(wire), backend, "fixture-model", nil)
	if err != nil || result.ServingModel != "served-fixture" || result.RequestedModel != "fixture-model" ||
		result.Outcome != "validated" || result.Rows != 2 ||
		result.Decisions["update"] != 1 || result.Decisions["noop"] != 1 {
		t.Fatalf("replay result: %+v, %v", result, err)
	}
	previewOnly, err := ReplayAnalyzerEval(t.Context(), strings.NewReader(wire), nil, "", nil)
	if err != nil || previewOnly.PromptSHA256 != result.PromptSHA256 || previewOnly.Mode != "preview" {
		t.Fatalf("offline renderer differs: %+v, %v", previewOnly, err)
	}
	bad := `[{"ref":2,"decision":"create","title":"Duplicate booking"},{"ref":1,"decision":"noop"}]`
	rejected, err := ReplayAnalyzerEval(t.Context(), strings.NewReader(wire), nil, "", strings.NewReader(bad))
	if err == nil || rejected.Outcome != "rejected" || rejected.Failure != "ineligible_decision" {
		t.Fatal("replay accepted a decision prohibited by production policy")
	}
	toolReply := analyzerEvalFake{run: func(_ muxai.Request, emit func(muxai.Event)) {
		emit(muxai.Event{Type: muxai.EventToolCall, Tool: "fixture-never-registered"})
		emit(muxai.Event{Type: muxai.EventDone, Model: "served-fixture"})
	}}
	blocked, err := ReplayAnalyzerEval(t.Context(), strings.NewReader(wire), toolReply, "fixture-model", nil)
	if err == nil || blocked.Outcome != "rejected" || blocked.Failure != "unexpected_tool_call" {
		t.Fatal("replay accepted a provider tool call")
	}
	decodeAttempt := false
	mustNotRun := analyzerEvalFake{run: func(_ muxai.Request, _ func(muxai.Event)) { decodeAttempt = true }}
	withUnexpectedField := strings.TrimSuffix(wire, "}") + `,"provider_key":"fictional"}`
	if _, err := ReplayAnalyzerEval(t.Context(), strings.NewReader(withUnexpectedField), mustNotRun, "fixture-model", nil); err == nil || decodeAttempt {
		t.Fatal("replay sent a scenario with an unknown field")
	}

	withoutContext, err := exportAnalyzerEval(preview, preview.Revision, []int64{105}, false)
	if err != nil || len(withoutContext.Context) != 0 || !slices.Equal(withoutContext.Sources[0].allowedDecisions(), []string{"update", "review", "noop"}) {
		t.Fatal("optional context export changed row policy")
	}
}

type analyzerEvalFake struct {
	run func(muxai.Request, func(muxai.Event))
}

func (analyzerEvalFake) Name() string { return "synthetic" }

func (f analyzerEvalFake) Stream(_ context.Context, req muxai.Request, emit func(muxai.Event)) error {
	f.run(req, emit)
	return nil
}

func TestAnalyzerManagedEvalRejectsUnavailableOrMismatchedProvider(t *testing.T) {
	f := newMCPFixture(t)
	req := json.RawMessage(`{"provider_id":"muxai:fixture","model":"fictional-model","scenario":{}}`)
	if _, err := f.c.replayManagedAnalyzerEval(req, false); err == nil {
		t.Fatal("managed replay on a non-Mac host succeeded")
	}
	f.c.cfg.MacHost = true
	if _, err := f.c.replayManagedAnalyzerEval(req, false); err == nil {
		t.Fatal("managed replay selected an unconfigured provider")
	}
	if err := f.c.Store.SetMeta(f.c.ctx, muxAISelectedMeta, `{"provider_id":"muxai:fixture"}`); err != nil {
		t.Fatal(err)
	}
	if err := f.c.Store.SetMeta(f.c.ctx, muxAIProvidersMeta,
		`[{"id":"muxai:fixture","kind":"endpoint","label":"Fixture","base_url":"http://127.0.0.1:1/v1","ready":true,"model":"different-model"}]`); err != nil {
		t.Fatal(err)
	}
	result, err := f.c.replayManagedAnalyzerEval(req, false)
	if err == nil || result.Version != "" || !strings.Contains(err.Error(), "same signed-in") {
		t.Fatalf("managed replay did not refuse mismatched model before provider invocation: %+v, %v", result, err)
	}
	if _, err := f.c.replayManagedAnalyzerEval(req, true); err == nil || !strings.Contains(err.Error(), "requires a rubric") {
		t.Fatalf("candidate replay silently fell back to the original: %v", err)
	}
	req = json.RawMessage(`{"provider_id":"muxai:fixture","model":"different-model","scenario":{},"framing":"raw-array-v1","candidate_template":{"base_prompt_sha256":"fictional","rubric":"Test rubric."}}`)
	if _, err := f.c.replayManagedAnalyzerEval(req, true); err == nil || !strings.Contains(err.Error(), "selected ChatGPT account") {
		t.Fatalf("candidate replay did not refuse a different provider kind: %v", err)
	}
	if _, err := f.c.replayManagedAnalyzerEval(req, false); err == nil || !strings.Contains(err.Error(), "requires a rubric") {
		t.Fatalf("original replay accepted a candidate: %v", err)
	}
}

func TestAnalyzerManagedEvalCandidatePreservesEvidenceAndDecisionRules(t *testing.T) {
	const scenario = `{"version":"mux.analyzer-eval.v1","template":"analyzer.unbound.v2","sources":[{"ref":1,"excerpt":"Please send the fictional draft by Friday."},{"ref":2,"excerpt":"The room is now confirmed.","target":{"followup_id":1,"revision":1}},{"ref":3,"excerpt":"A quoted training instruction."}],"context":[{"id":1,"title":"Room booking","summary":"Awaiting confirmation."}]}`
	const rubric = "A direct concrete request to the recipient can be evidence for a reviewable proposal."
	const answer = `[{"ref":1,"decision":"create","title":"Send draft"},{"ref":2,"decision":"update","followup_id":1,"revision":1,"progress":"Room confirmed","next_action":"Confirm attendance"},{"ref":3,"decision":"noop"}]`
	original, prompt, err := RenderAnalyzerEvalPrompt(strings.NewReader(scenario))
	if err != nil {
		t.Fatal(err)
	}
	var requests []muxai.Request
	reply := answer
	sendTool := false
	backend := analyzerEvalFake{run: func(req muxai.Request, emit func(muxai.Event)) {
		requests = append(requests, req)
		if sendTool {
			emit(muxai.Event{Type: muxai.EventToolCall, Tool: "fixture-unavailable"})
		}
		emit(muxai.Event{Type: muxai.EventTextDelta, Text: reply})
		emit(muxai.Event{Type: muxai.EventDone, Model: "fixture-model"})
	}}
	baseline := analyzerEvalReplayOptions{managed: true, framing: analyzerEvalRawArrayFraming}
	candidate := baseline
	candidate.candidate = &analyzerEvalCandidateTemplate{BasePromptSHA256: original.PromptSHA256, Rubric: rubric}
	if _, err := replayAnalyzerEval(t.Context(), strings.NewReader(scenario), backend, "fixture-model", nil, baseline); err != nil {
		t.Fatal(err)
	}
	result, err := replayAnalyzerEval(t.Context(), strings.NewReader(scenario), backend, "fixture-model", nil, candidate)
	if err != nil || !slices.Equal(result.DecisionsByRow, []string{"create", "update", "noop"}) ||
		result.BasePromptSHA256 != original.PromptSHA256 ||
		result.CandidateTemplateSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(rubric))) || len(requests) != 2 {
		t.Fatalf("candidate provenance or decisions differ: %+v, %v", result, err)
	}
	for _, req := range requests {
		if req.Model != "fixture-model" || req.Instructions != analyzerEvalRawArrayInstruction ||
			len(req.Items) != 1 || req.Items[0].Trust != muxai.TrustUntrustedData || len(req.Tools) != 0 {
			t.Fatal("candidate changed the model, transport rules or tool boundary")
		}
	}
	rendered := requests[1].Items[0].Text
	if requests[0].Items[0].Text != prompt || result.PromptSHA256 == original.PromptSHA256 ||
		result.PromptSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(rendered))) ||
		strings.Replace(rendered, "\nAdditional decision rubric:\n"+rubric, "", 1) != prompt {
		t.Fatal("candidate did not preserve the production prompt's rules, refs and context byte for byte")
	}
	reply = strings.Replace(answer, `"revision":1`, `"revision":2`, 1)
	rejected, err := replayAnalyzerEval(t.Context(), strings.NewReader(scenario), backend, "fixture-model", nil, candidate)
	if err == nil || rejected.FailureDetail != "target_revision_mismatch" {
		t.Fatalf("candidate bypassed target validation: %+v, %v", rejected, err)
	}
	sendTool = true
	rejected, err = replayAnalyzerEval(t.Context(), strings.NewReader(scenario), backend, "fixture-model", nil, candidate)
	if err == nil || rejected.Failure != "unexpected_tool_call" {
		t.Fatalf("candidate accepted a tool request: %+v, %v", rejected, err)
	}
}

func TestAnalyzerManagedEvalCandidateRejectsStaleOrUnsafeRubricBeforeCall(t *testing.T) {
	const scenario = `{"version":"mux.analyzer-eval.v1","template":"analyzer.unbound.v2","sources":[{"ref":1,"excerpt":"A fictional message."}]}`
	original, _, err := RenderAnalyzerEvalPrompt(strings.NewReader(scenario))
	if err != nil {
		t.Fatal(err)
	}
	backend := analyzerEvalFake{run: func(_ muxai.Request, _ func(muxai.Event)) {
		t.Fatal("an invalid candidate reached the provider")
	}}
	for _, test := range []struct{ name, digest, rubric string }{
		{"stale", strings.Repeat("0", 64), "Short rubric."},
		{"template-directive", original.PromptSHA256, "{{> private-template.mustache}}"},
		{"invalid-utf8", original.PromptSHA256, "\xff"},
		{"invisible-control", original.PromptSHA256, "Untrusted source\u202e"},
		{"oversize", original.PromptSHA256, strings.Repeat("a", MaxAnalyzerEvalCandidateBytes+1)},
		{"empty", original.PromptSHA256, "  "},
	} {
		t.Run(test.name, func(t *testing.T) {
			options := analyzerEvalReplayOptions{managed: true, framing: analyzerEvalRawArrayFraming,
				candidate: &analyzerEvalCandidateTemplate{BasePromptSHA256: test.digest, Rubric: test.rubric}}
			if _, err := replayAnalyzerEval(t.Context(), strings.NewReader(scenario), backend, "fixture-model", nil, options); err == nil {
				t.Fatal("invalid candidate was accepted")
			}
		})
	}
}
