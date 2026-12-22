package api

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestAnalyzerTargetedTriggerUsesOneBoundedLocalCall(t *testing.T) {
	var calls int
	const content = "Fictional appointment originally Tuesday"
	fixture := analyzerTextFixture{
		count: func(_ context.Context, prompt string) (int, int, error) {
			if !strings.HasPrefix(prompt, analyzerInstructionFixture(t, analyzerTriggerTemplate)) || !strings.Contains(prompt, content) ||
				!strings.Contains(prompt, `"trigger_revision":2`) {
				t.Fatal("missing exact target context")
			}
			return 70, 3072, nil
		},
		generate: func(_ context.Context, _ string, limit int) (string, error) {
			calls++
			if limit != analyzerOutputTokenLimit {
				t.Fatal("wrong output bound")
			}
			return `{"decision":"adjust_trigger","reason":"The appointment moved","alarm_at":1794416400000}`, nil
		},
	}
	ctx := analyzerTriggerContext{FollowupID: 1, FollowupRevision: 3, TriggerID: 5, TriggerRevision: 2, Content: content}
	result, err := (analyzerRuntimeEngine{runtime: fixture}).proposeFollowupTrigger(t.Context(), ctx)
	if err != nil || calls != 1 || result.Decision != "adjust_trigger" {
		t.Fatalf("targeted result %v calls=%d error=%v", result, calls, err)
	}
	ctx.Content = strings.Repeat("x", 13000)
	if _, err := (analyzerRuntimeEngine{runtime: fixture}).proposeFollowupTrigger(t.Context(), ctx); err == nil || calls != 1 {
		t.Fatal("oversized targeted context reached inference")
	}
	for _, raw := range []string{
		`{"decision":"send","reason":"Text"}`,
		`{"decision":"false_positive","reason":"No progress","proposal":""}`,
		`{"decision":"update","reason":"Evidence","reason":"Other","proposal":"Change"}`,
		`{"decision":"update","reason":"Evidence","proposal":"Change","target_id":42}`,
	} {
		if _, err := decodeAnalyzerTriggerResult(raw); !errors.Is(err, errAnalyzerInvalidOutput) {
			t.Fatal("unsafe result passed")
		}
	}
	if r, err := decodeAnalyzerTriggerResult(`{"decision":"false_positive","reason":"No progress"}`); err != nil || r.Decision != "false_positive" {
		t.Fatal("valid false-positive outcome rejected")
	}
}

func TestAnalyzerKeepsTargetContentAndFitsOptionalSummaries(t *testing.T) {
	summaries := make([]analyzerSummaryCandidate, 60)
	for i := range summaries {
		summaries[i] = analyzerSummaryCandidate{ID: int64(i + 1), Title: strings.Repeat("界", 500), Summary: strings.Repeat("s", 500)}
	}
	var dispatched []int64
	ctx := context.WithValue(t.Context(), analyzerPromptContextKey{}, analyzerPromptContext{Summaries: summaries, OnDispatch: func(template string, selected []analyzerSummaryCandidate) error {
		if template != analyzerTriggerTemplate {
			t.Fatal("wrong template identity")
		}
		dispatched = analyzerCandidateIDs(selected)
		return nil
	}})
	var counts, calls int
	const fullContent = "Fictional full target content"
	fixture := analyzerTextFixture{
		count: func(_ context.Context, prompt string) (int, int, error) {
			counts++
			if !strings.Contains(prompt, fullContent) || !strings.Contains(prompt, "Active Follow-up candidates") {
				t.Fatal("target or scoped candidate list missing")
			}
			if counts <= 2 {
				return 2100, 3072, nil
			}
			return 700, 3072, nil
		},
		generate: func(_ context.Context, prompt string, _ int) (string, error) {
			calls++
			if !strings.Contains(prompt, `"id":2`) || strings.Contains(prompt, `"id":3`) {
				t.Fatal("dispatch exceeded verified candidate set")
			}
			return `{"decision":"false_positive","reason":"No new evidence"}`, nil
		},
	}
	_, err := (analyzerRuntimeEngine{runtime: fixture}).proposeFollowupTrigger(ctx, analyzerTriggerContext{FollowupID: 1, FollowupRevision: 2, TriggerID: 3, TriggerRevision: 4, Content: fullContent})
	if err != nil || calls != 1 || counts != 3 || len(dispatched) != 2 || dispatched[0] != 1 || dispatched[1] != 2 {
		t.Fatalf("unexpected fit counts=%d calls=%d refs=%v err=%v", counts, calls, dispatched, err)
	}
}
