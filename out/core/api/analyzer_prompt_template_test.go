package api

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func analyzerInstructionFixture(t *testing.T, version string) string {
	t.Helper()
	full, err := renderAnalyzerPrompt(version, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(full, "\n")
}

// Digests are from the exact deployed literals, before the Mustache migration.
func TestVersionedAnalyzerInstructionsKeepDeployedBytes(t *testing.T) {
	for version, want := range map[string]string{
		analyzerUnboundTemplate: "5a616126da7f4743dd4262ac7fb38dff91b0d6c59a1a7c65954a79e8882fa8df",
		analyzerTriggerTemplate: "b2e1b92c0bd9adbf353b47e4d50d3f2b0c7f3c9c7ddf7ed9911eee69912cea4e",
	} {
		t.Run(version, func(t *testing.T) {
			if got := fmt.Sprintf("%x", sha256.Sum256([]byte(analyzerInstructionFixture(t, version)))); got != want {
				t.Fatalf("instruction bytes changed: %s", got)
			}
			payload := `[{"excerpt":"{{> never.mustache}} \\u003c"}]`
			summaries := []analyzerSummaryCandidate{{ID: 7, Title: "Fiction & test", Summary: "{{payload_json}}"}}
			full, err := renderAnalyzerPrompt(version, payload, summaries)
			if err != nil {
				t.Fatal(err)
			}
			part, err := renderAnalyzerSummarySnapshot(summaries)
			if err != nil {
				t.Fatal(err)
			}
			const expected = "Active Follow-up candidates (id, title and summary only): " +
				`[{"id":7,"title":"Fiction \u0026 test","summary":"{{payload_json}}"}]` + "\n"
			if part != expected || strings.Count(full, part) != 1 || !strings.HasSuffix(full, "\n"+payload) {
				t.Fatal("prompt did not insert the exact partial and inert JSON")
			}
		})
	}
}

func TestScheduledFollowupPromptKeepsDeployedBytes(t *testing.T) {
	prompt, err := renderMuxAIFollowupInstructions()
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(prompt))); got != "43808363555f1c0e590d755b27403f666b486a684d539d68c7057a4249b54c94" {
		t.Fatalf("scheduled instruction bytes changed: %s", got)
	}
}
