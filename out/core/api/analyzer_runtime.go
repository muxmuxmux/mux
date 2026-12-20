package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"most/core/prompts"
	"most/core/store"
)

// The platform supplies a packaged, offline implementation. These methods accept only a
// complete prompt and numerical limits: no endpoint, credentials, tools or file paths.
type analyzerTextRuntime interface {
	Count(context.Context, string) (inputTokens, contextTokens int, err error)
	Generate(context.Context, string, int) (string, error)
}

type analyzerRuntimeEngine struct {
	runtime analyzerTextRuntime
}

func (e analyzerRuntimeEngine) activityModel(phase string) string {
	if runtime, ok := e.runtime.(analyzerNativeRuntime); ok && phase == "model_started" {
		return string(runtime.model)
	}
	return ""
}

const (
	analyzerInputTokenLimit    = 2000
	analyzerArrivalInputTokens = 768
	analyzerArrivalPromptBytes = 4096
	analyzerOutputTokenLimit   = 1024
	analyzerOutputByteLimit    = 16 * 1024
	analyzerRuntimeDeadline    = 20 * time.Second
)

var (
	errAnalyzerContextLimit = errors.New("local Analyzer context budget exceeded")
	errAnalyzerTokenCount   = errors.New("local Analyzer token counting failed")
	errAnalyzerGeneration   = errors.New("local Analyzer generation failed")
)

type analyzerNativeGenerationError string

const (
	analyzerGenerationSetup       analyzerNativeGenerationError = "generation_setup_failed"
	analyzerGenerationDecode      analyzerNativeGenerationError = "generation_decode_failed"
	analyzerGenerationOutputLimit analyzerNativeGenerationError = "generation_output_limit"
)

func (e analyzerNativeGenerationError) Error() string { return string(e) }

func analyzerRuntimeStageError(ctx context.Context, err, stage error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var stop analyzerStop
	if errors.As(err, &stop) {
		return stop
	}
	var nativeGenerationError analyzerNativeGenerationError
	if errors.As(err, &nativeGenerationError) {
		return nativeGenerationError
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) ||
		errors.Is(err, errAnalyzerNativeUnavailable) || errors.Is(err, errAnalyzerContextLimit) {
		return err
	}
	return stage
}

func analyzerFailureReason(err error) string {
	var nativeGenerationError analyzerNativeGenerationError
	if errors.As(err, &nativeGenerationError) {
		return string(nativeGenerationError)
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "inference_deadline"
	case errors.Is(err, errAnalyzerContextLimit):
		return "context_limit"
	case errors.Is(err, errAnalyzerTokenCount):
		return "token_count_failed"
	case errors.Is(err, errAnalyzerNativeUnavailable):
		return "runtime_unavailable"
	case errors.Is(err, errAnalyzerGeneration):
		return "generation_failed"
	case errors.Is(err, errAnalyzerProviderRequest):
		return "provider_request_failed"
	default:
		return "inference_failed"
	}
}

const analyzerUnboundTemplate = "analyzer.unbound.v2"
const analyzerTrackingTemplate = "analyzer.tracking.v1"
const analyzerTrackingCorrectionTemplate = "analyzer.tracking.v2"

func analyzerTrackingPromptVersion(version string) bool {
	return version == analyzerTrackingTemplate || version == analyzerTrackingCorrectionTemplate
}

type analyzerPromptContextKey struct{}

type analyzerPromptContext struct {
	Summaries         []analyzerSummaryCandidate
	OnDispatch        func(template string, summaries []analyzerSummaryCandidate) error
	OnArrivalDispatch func(template string, selected []analyzerSummaryCandidate, fitted []analyzerCandidate) error
}

type analyzerSummaryCandidate = store.InboxFollowupCandidate

func analyzerSummaryPrefix(input []analyzerSummaryCandidate, limit int) []analyzerSummaryCandidate {
	input = input[:min(len(input), limit, 20)]
	out := make([]analyzerSummaryCandidate, 0, len(input))
	for _, candidate := range input {
		title, summary := []rune(candidate.Title), []rune(candidate.Summary)
		candidate.Title = string(title[:min(len(title), 80)])
		candidate.Summary = string(summary[:min(len(summary), 100)])
		out = append(out, candidate)
	}
	return out
}

const analyzerSummarySnapshotTemplate = "analyzer/active-candidates/request.mustache"

func analyzerTemplateSourceName(version string) string {
	switch version {
	case analyzerUnboundTemplate:
		return "analyzer/arrival-batch/request.mustache"
	case analyzerTrackingTemplate:
		return "analyzer/tracking-batch/request.mustache"
	case analyzerTrackingCorrectionTemplate:
		return "analyzer/tracking-correction-batch/request.mustache"
	case analyzerTriggerTemplate:
		return "analyzer/targeted-trigger/request.mustache"
	}
	return ""
}

func renderAnalyzerPrompt(version, payload string, summaries []analyzerSummaryCandidate) (string, error) {
	name := analyzerTemplateSourceName(version)
	if name == "" {
		return "", errors.New("unknown Analyzer prompt version")
	}
	data := map[string]any{"payload_json": payload, "include_summaries": summaries != nil}
	if summaries != nil {
		raw, err := json.Marshal(summaries)
		if err != nil {
			return "", err
		}
		data["summaries_json"] = string(raw)
	}
	return prompts.Render(name, data)
}

func renderAnalyzerSummarySnapshot(summaries []analyzerSummaryCandidate) (string, error) {
	if summaries == nil {
		summaries = []analyzerSummaryCandidate{}
	}
	raw, err := json.Marshal(summaries)
	if err != nil {
		return "", err
	}
	return prompts.Render(analyzerSummarySnapshotTemplate, map[string]any{"summaries_json": string(raw)})
}

func analyzerRuntimePrompt(candidates []analyzerCandidate) (string, error) {
	return renderUnboundAnalyzerPrompt(candidates, nil)
}

func analyzerArrivalTemplate(candidates []analyzerCandidate) string {
	if slices.ContainsFunc(candidates, func(candidate analyzerCandidate) bool {
		return candidate.Tracking != nil && candidate.Tracking.Current != ""
	}) {
		return analyzerTrackingCorrectionTemplate
	}
	if slices.ContainsFunc(candidates, func(candidate analyzerCandidate) bool { return candidate.Tracking != nil }) {
		return analyzerTrackingTemplate
	}
	return analyzerUnboundTemplate
}

func renderUnboundAnalyzerPrompt(candidates []analyzerCandidate, summaries []analyzerSummaryCandidate) (string, error) {
	type promptRow struct {
		analyzerCandidate
		AllowedDecisions []string `json:"allowed_decisions"`
	}
	rows := make([]promptRow, 0, len(candidates))
	for _, c := range candidates {
		rows = append(rows, promptRow{analyzerCandidate: c, AllowedDecisions: c.allowedDecisions()})
	}
	data, err := json.Marshal(rows)
	if err != nil || len(data) > 12000 {
		return "", err
	}
	return renderAnalyzerPrompt(analyzerArrivalTemplate(candidates), string(data), summaries)
}

func (e analyzerRuntimeEngine) Propose(parent context.Context, candidates []analyzerCandidate) ([]analyzerProposal, error) {
	return e.propose(parent, candidates, false)
}

func (e analyzerRuntimeEngine) proposeBoundedArrival(parent context.Context, candidates []analyzerCandidate) ([]analyzerProposal, error) {
	return e.propose(parent, candidates, true)
}

func (e analyzerRuntimeEngine) propose(parent context.Context, candidates []analyzerCandidate, boundedArrival bool) ([]analyzerProposal, error) {
	if e.runtime == nil {
		return nil, errAnalyzerNativeUnavailable
	}
	candidateLimit, inputTokenLimit, promptByteLimit := store.AnalyzerBatchLimit, analyzerInputTokenLimit, AnalyzerNativePromptByteLimit
	summaryLimits := []int{20, 8, 2, 0}
	if boundedArrival {
		candidateLimit, inputTokenLimit, promptByteLimit = 1, analyzerArrivalInputTokens, analyzerArrivalPromptBytes
		summaryLimits = []int{2, 0}
	}
	if len(candidates) == 0 || len(candidates) > candidateLimit {
		return nil, errors.New("local Analyzer candidate batch unavailable")
	}
	ctx, cancel := context.WithTimeout(parent, analyzerRuntimeDeadline)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	candidates = append([]analyzerCandidate(nil), candidates...)
	version := analyzerArrivalTemplate(candidates)
	generate := e.runtime.Generate
	if analyzerTrackingPromptVersion(version) {
		if runtime, ok := e.runtime.(interface {
			GenerateTracking(context.Context, string, int) (string, error)
		}); ok {
			generate = runtime.GenerateTracking
		}
	}
	audit, hasAudit := parent.Value(analyzerPromptContextKey{}).(analyzerPromptContext)
	// Shrink only the excerpts. Preserve every ref so a valid result covers the exact batch.
	for _, excerptLimit := range []int{500, 250, 120, 40} {
		for i := range candidates {
			runes := []rune(candidates[i].Excerpt)
			candidates[i].Excerpt = string(runes[:min(len(runes), excerptLimit)])
		}
		var prompt string
		fitted := false
		var selected []analyzerSummaryCandidate
		for _, limit := range summaryLimits {
			summaries := analyzerSummaryPrefix(audit.Summaries, limit)
			if audit.Summaries == nil {
				summaries = nil
			}
			wire, err := renderUnboundAnalyzerPrompt(candidates, summaries)
			if err != nil {
				return nil, err
			}
			if wire == "" {
				break
			}
			if len(wire) > promptByteLimit {
				if len(summaries) == 0 {
					break
				}
				continue
			}
			input, capacity, err := e.runtime.Count(ctx, wire)
			if err != nil {
				return nil, analyzerRuntimeStageError(ctx, err, errAnalyzerTokenCount)
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if input <= 0 || capacity <= 0 {
				return nil, errAnalyzerTokenCount
			}
			if capacity <= analyzerOutputTokenLimit {
				return nil, errAnalyzerContextLimit
			}
			if input > min(inputTokenLimit, capacity-analyzerOutputTokenLimit) {
				if len(summaries) == 0 {
					break
				}
				continue
			}
			selected = summaries
			prompt, fitted = wire, true
			break
		}
		if !fitted {
			continue
		}
		if hasAudit && audit.OnDispatch != nil {
			if err := audit.OnDispatch(version, selected); err != nil {
				return nil, err
			}
		}
		if hasAudit && audit.OnArrivalDispatch != nil {
			if err := audit.OnArrivalDispatch(version, selected, candidates); err != nil {
				return nil, err
			}
		}
		raw, err := generate(ctx, prompt, analyzerOutputTokenLimit)
		if err != nil {
			return nil, analyzerRuntimeStageError(ctx, err, errAnalyzerGeneration)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return decodeAnalyzerRuntimeOutput(candidates, raw)
	}
	return nil, errAnalyzerContextLimit
}

func decodeAnalyzerRuntimeOutput(candidates []analyzerCandidate, raw string) ([]analyzerProposal, error) {
	proposals, _, err := checkAnalyzerRuntimeOutput(candidates, raw)
	return proposals, err
}

// checkAnalyzerRuntimeOutput returns a fixed diagnostic for the managed eval
// caller. Production uses the same validator and its existing error values.
func checkAnalyzerRuntimeOutput(candidates []analyzerCandidate, raw string) ([]analyzerProposal, string, error) {
	trimmed := strings.Trim(raw, " \t\r\n")
	switch {
	case trimmed == "":
		return nil, "empty_output", errAnalyzerInvalidOutput
	case len(raw) > analyzerOutputByteLimit:
		return nil, "output_byte_limit", errAnalyzerInvalidOutput
	case !utf8.ValidString(raw):
		return nil, "invalid_utf8", errAnalyzerInvalidOutput
	case strings.HasPrefix(trimmed, "```"):
		return nil, "markdown_fence", errAnalyzerInvalidOutput
	case !strings.HasPrefix(trimmed, "["):
		if json.Valid([]byte(trimmed)) || strings.HasPrefix(trimmed, "{") {
			return nil, "expected_json_array", errAnalyzerInvalidOutput
		}
		return nil, "non_json_prefix", errAnalyzerInvalidOutput
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	var objects []json.RawMessage
	if err := decoder.Decode(&objects); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, "incomplete_json_array", errAnalyzerInvalidOutput
		}
		return nil, "invalid_json_array", errAnalyzerInvalidOutput
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if strings.HasSuffix(trimmed, "```") {
			return nil, "markdown_fence", errAnalyzerInvalidOutput
		}
		return nil, "trailing_output", errAnalyzerInvalidOutput
	}
	if len(objects) != len(candidates) {
		return nil, "row_count_mismatch", errAnalyzerInvalidOutput
	}
	proposals := make([]analyzerProposal, len(objects))
	for i, object := range objects {
		if issue := decodeAnalyzerProposalObject(object, &proposals[i]); issue != "" {
			return nil, issue, errAnalyzerInvalidOutput
		}
	}
	if _, err := validateAnalyzerProposals(candidates, proposals); err != nil {
		return nil, analyzerProposalIssue(candidates, proposals), err
	}
	return proposals, "", nil
}

// A round-trip into a struct alone would accept duplicate keys, case aliases and null values.
func decodeAnalyzerProposalObject(raw json.RawMessage, proposal *analyzerProposal) string {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return "row_not_object"
	}
	seen := make(map[string]bool, 7)
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok {
			return "row_not_object"
		}
		if seen[key] {
			return "duplicate_row_field"
		}
		seen[key] = true
		var target any
		switch key {
		case "ref":
			target = &proposal.Ref
		case "decision":
			target = &proposal.Decision
		case "title":
			target = &proposal.Title
		case "progress":
			target = &proposal.Progress
		case "next_action":
			target = &proposal.NextAction
		case "followup_id":
			target = &proposal.FollowupID
		case "revision":
			target = &proposal.Revision
		default:
			return "unknown_row_field"
		}
		var value json.RawMessage
		if decoder.Decode(&value) != nil || string(value) == "null" || json.Unmarshal(value, target) != nil {
			return "invalid_row_field_type"
		}
	}
	if !seen["ref"] || !seen["decision"] {
		return "missing_required_field"
	}
	switch proposal.Decision {
	case "noop", "tracking_update":
		if len(seen) != 2 {
			return "disallowed_decision_field"
		}
	case "create", "review":
		if !seen["title"] {
			return "missing_required_field"
		}
		if seen["followup_id"] || seen["revision"] || seen["next_action"] {
			return "disallowed_decision_field"
		}
	case "update":
		if !seen["followup_id"] || !seen["revision"] || !seen["progress"] || !seen["next_action"] {
			return "missing_required_field"
		}
		if seen["title"] {
			return "disallowed_decision_field"
		}
	default:
		return "unknown_decision"
	}
	return ""
}

// The authoritative decision validator already rejected. Recover an allowlisted
// explanation without using raw refs, fields or provider messages in the report.
func analyzerProposalIssue(candidates []analyzerCandidate, proposals []analyzerProposal) string {
	seen := make(map[int64]bool, len(proposals))
	for _, proposal := range proposals {
		if seen[proposal.Ref] {
			return "duplicate_row_ref"
		}
		seen[proposal.Ref] = true
		at := slices.IndexFunc(candidates, func(candidate analyzerCandidate) bool { return candidate.Ref == proposal.Ref })
		if at < 0 {
			return "unexpected_row_ref"
		}
		if !validAnalyzerProposalFields(proposal) {
			return "invalid_row_field_value"
		}
		candidate := candidates[at]
		if !slices.Contains(candidate.allowedDecisions(), proposal.Decision) {
			return "decision_disallowed_for_row"
		}
		if !candidate.permits(proposal) {
			return "target_revision_mismatch"
		}
	}
	return "invalid_row"
}

func analyzerCandidateAudit(candidates []analyzerCandidate) []store.AnalyzerPromptCandidate {
	out := make([]store.AnalyzerPromptCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		row := store.AnalyzerPromptCandidate{Ref: candidate.Ref, ExcerptRunes: utf8.RuneCountInString(candidate.Excerpt), Ambiguous: candidate.Ambiguous}
		if candidate.Target != nil {
			row.FollowupID, row.Revision = candidate.Target.ID, candidate.Target.Revision
		}
		out = append(out, row)
	}
	return out
}
