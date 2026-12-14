package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"most/core/followupsync"
)

type followupSyncRuntimeFixture struct {
	analyzerTextFixture
}

func (f followupSyncRuntimeFixture) GenerateFollowupSync(ctx context.Context, prompt string, limit int) (string, error) {
	return f.generate(ctx, prompt, limit)
}

func TestFollowupSyncLocalProposalUsesOnlyConflictingText(t *testing.T) {
	var counts, generates int
	conflict := followupsync.Conflict{
		ID: strings.Repeat("a", 64), Field: followupsync.Progress,
		Variants: []followupsync.Variant{
			{Dot: followupsync.Dot{Writer: strings.Repeat("b", 64), Sequence: 42}, Value: followupsync.Value{Text: "Left a callback"}},
			{Dot: followupsync.Dot{Writer: strings.Repeat("c", 64), Sequence: 50}, Value: followupsync.Value{Text: "Checked the calendar"}},
		},
	}
	engine := followupSyncRuntimeFixture{analyzerTextFixture{
		count: func(_ context.Context, prompt string) (int, int, error) {
			counts++
			if !strings.Contains(prompt, "Left a callback") || !strings.Contains(prompt, "Checked the calendar") ||
				strings.Contains(prompt, conflict.ID) || strings.Contains(prompt, conflict.Variants[0].Dot.Writer) {
				t.Fatal("local prompt did not precisely project the competing values")
			}
			return 100, 2000, nil
		},
		generate: func(_ context.Context, _ string, outputLimit int) (string, error) {
			generates++
			if outputLimit != followupSyncOutputTokens {
				t.Fatal("generation has wrong bound")
			}
			return `{"outcome":"proposed","text":"Left a callback and checked the calendar"}`, nil
		},
	}}
	got := followupSyncProposal(t.Context(), engine, conflict, func() bool { return true })
	if got.Outcome != followupsync.ReviewProposed || got.Conflict != conflict.ID || !got.Valid() || counts != 1 || generates != 1 {
		t.Fatal("eligible distinct text conflict did not make one bounded proposal")
	}
	got = followupSyncProposal(t.Context(), engine, conflict, func() bool { return false })
	if got.Outcome != followupsync.ReviewRequired || counts != 1 || generates != 1 {
		t.Fatal("withheld text nevertheless reached the model")
	}
	conflict.Field = followupsync.Lifecycle
	got = followupSyncProposal(t.Context(), engine, conflict, func() bool { return true })
	if got.Outcome != followupsync.ReviewRequired || counts != 1 || generates != 1 {
		t.Fatal("lifecycle conflict reached the model")
	}
}

func TestFollowupSyncRejectsInvalidOrAmbiguousModelOutput(t *testing.T) {
	fallback := followupsync.Review{Conflict: strings.Repeat("a", 64), Field: followupsync.Title, Outcome: followupsync.ReviewRequired}
	for _, output := range []string{
		`{"outcome":"proposed","text":"One","text":"Two"}`,
		`{"outcome":"proposed","text":"The meeting is at noon","route":"unknown"}`,
		`{"outcome":"proposed","text":null}`,
		`{"outcome":"proposed","text":" "}`,
		`{"outcome":"proposed","text":"Proposal"} {}`,
		`{"outcome":"send","text":"Proposal"}`,
		`{"outcome":"needs_review"}`,
		`{"outcome":"proposed","text":"` + strings.Repeat("x", 201) + `"}`,
	} {
		if got := parseFollowupSyncProposal(fallback, output); got != fallback {
			t.Fatal("unsafe model output became an available proposal")
		}
	}
}

func TestFollowupSyncNativeRequestsDedicatedObjectGrammar(t *testing.T) {
	var host AnalyzerNativeHost
	var operations []string
	const combined = "Retained the \"draft\".\n\nChecked the path C:\\fixture."
	if !host.Register(func(raw []byte) bool {
		var req analyzerNativeRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Fatal(err)
		}
		operations = append(operations, req.Operation)
		result := analyzerNativeResult{ID: req.ID}
		switch req.Operation {
		case "count":
			result.InputTokens, result.ContextTokens = 60, 2000
		case "generate_followup_sync":
			if req.OutputTokens != followupSyncOutputTokens {
				t.Fatal("native conflict requests must keep their reviewed output bound")
			}
			result.Output = `{"outcome":"proposed","text":"Retained the \"draft\".\n\nChecked the path C:\\fixture."}`
		default:
			t.Fatalf("unexpected conflict operation %q", req.Operation)
		}
		wire, _ := json.Marshal(result)
		return host.Complete(wire)
	}, true) {
		t.Fatal("native fixture registration failed")
	}
	engine, err := host.engineFor(AnalyzerBackground)
	if err != nil {
		t.Fatal(err)
	}
	runtime, supported := engine.runtime.(followupSyncTextRuntime)
	if !supported {
		t.Fatal("background native runtime lacks dedicated Follow-up sync generation")
	}
	conflict := followupsync.Conflict{ID: strings.Repeat("a", 64), Field: followupsync.Content,
		Variants: []followupsync.Variant{{Value: followupsync.Value{Text: "Retained the \"draft\"."}},
			{Value: followupsync.Value{Text: "Checked the path C:\\fixture."}}}}
	got := followupSyncProposal(t.Context(), runtime, conflict, func() bool { return true })
	if got.Outcome != followupsync.ReviewProposed || got.Text != combined || strings.Join(operations, ",") != "count,generate_followup_sync" {
		t.Fatal("strict conflict decoding did not preserve the dedicated operation and escaped original text")
	}
}
