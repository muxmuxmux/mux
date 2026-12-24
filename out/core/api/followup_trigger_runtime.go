package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

const analyzerTriggerTemplate = "analyzer.trigger.v1"

type analyzerTriggerContext struct {
	FollowupID       int64           `json:"followup_id"`
	FollowupRevision int64           `json:"followup_revision"`
	TriggerID        int64           `json:"trigger_id"`
	TriggerRevision  int64           `json:"trigger_revision"`
	OccurrenceTS     int64           `json:"occurrence_ts"`
	Kind             string          `json:"kind"`
	Title            string          `json:"title"`
	Content          string          `json:"content"`
	Evidence         string          `json:"evidence,omitempty"`
	Summary          string          `json:"summary"`
	NextAction       string          `json:"next_action"`
	TriggerConfig    json.RawMessage `json:"trigger,omitempty"`
}

type analyzerTriggerResult struct {
	Decision   string  `json:"decision"`
	Reason     string  `json:"reason"`
	NextAction string  `json:"next_action,omitempty"`
	Content    *string `json:"content,omitempty"`
	Disable    bool    `json:"disable,omitempty"`
	AlarmAt    int64   `json:"alarm_at,omitempty"`
}

func (e analyzerRuntimeEngine) proposeFollowupTrigger(ctx context.Context, input analyzerTriggerContext) (analyzerTriggerResult, error) {
	var result analyzerTriggerResult
	if e.runtime == nil {
		return result, errAnalyzerNativeUnavailable
	}
	if input.FollowupID <= 0 || input.FollowupRevision <= 0 || input.TriggerID <= 0 || input.TriggerRevision <= 0 {
		return result, errors.New("targeted Analyzer anchor unavailable")
	}
	audit, ok := ctx.Value(analyzerPromptContextKey{}).(analyzerPromptContext)
	ctx, cancel := context.WithTimeout(ctx, analyzerRuntimeDeadline)
	defer cancel()
	data, err := json.Marshal(input)
	if err != nil {
		return result, err
	}
	if len(data) > 12000 {
		return result, errAnalyzerContextLimit
	}
	var prompt string
	var selected []analyzerSummaryCandidate
	for _, limit := range []int{20, 8, 2, 0} {
		summaries := analyzerSummaryPrefix(audit.Summaries, limit)
		if audit.Summaries == nil {
			summaries = nil
		}
		wire, err := renderAnalyzerPrompt(analyzerTriggerTemplate, string(data), summaries)
		if err != nil {
			return result, err
		}
		if len(wire) > AnalyzerNativePromptByteLimit {
			if len(summaries) == 0 {
				break
			}
			continue
		}
		count, capacity, err := e.runtime.Count(ctx, wire)
		if err != nil {
			return result, analyzerRuntimeStageError(ctx, err, errAnalyzerTokenCount)
		}
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if count <= 0 || capacity <= 0 {
			return result, errAnalyzerTokenCount
		}
		if capacity <= analyzerOutputTokenLimit {
			return result, errAnalyzerContextLimit
		}
		if count <= min(analyzerInputTokenLimit, capacity-analyzerOutputTokenLimit) {
			prompt, selected = wire, summaries
			break
		}
		if len(summaries) == 0 {
			break
		}
	}
	if prompt == "" {
		return result, errAnalyzerContextLimit
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if ok && audit.OnDispatch != nil {
		if err := audit.OnDispatch(analyzerTriggerTemplate, selected); err != nil {
			return result, err
		}
	}
	generate := e.runtime.Generate
	if targeted, ok := e.runtime.(interface {
		GenerateTargeted(context.Context, string, int) (string, error)
	}); ok {
		generate = targeted.GenerateTargeted
	}
	raw, err := generate(ctx, prompt, analyzerOutputTokenLimit)
	if err != nil {
		return result, analyzerRuntimeStageError(ctx, err, errAnalyzerGeneration)
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	return decodeAnalyzerTriggerResult(raw)
}

func decodeAnalyzerTriggerResult(raw string) (analyzerTriggerResult, error) {
	var result analyzerTriggerResult
	if len(raw) == 0 || len(raw) > analyzerOutputByteLimit || !utf8.ValidString(raw) {
		return result, errAnalyzerInvalidOutput
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return result, errAnalyzerInvalidOutput
	}
	seen := map[string]bool{}
	for dec.More() {
		token, err := dec.Token()
		key, ok := token.(string)
		if err != nil || !ok || seen[key] {
			return result, errAnalyzerInvalidOutput
		}
		seen[key] = true
		var value any
		switch key {
		case "decision":
			value = &result.Decision
		case "reason":
			value = &result.Reason
		case "next_action":
			value = &result.NextAction
		case "content":
			value = &result.Content
		case "disable":
			value = &result.Disable
		case "alarm_at":
			value = &result.AlarmAt
		default:
			return result, errAnalyzerInvalidOutput
		}
		var field json.RawMessage
		if err := dec.Decode(&field); err != nil || string(field) == "null" || json.Unmarshal(field, value) != nil {
			return result, errAnalyzerInvalidOutput
		}
	}
	if token, err := dec.Token(); err != nil || token != json.Delim('}') || dec.Decode(new(any)) != io.EOF {
		return result, errAnalyzerInvalidOutput
	}
	if result.Reason == "" || result.Reason != strings.TrimSpace(result.Reason) || len(result.Reason) > 240 {
		return result, errAnalyzerInvalidOutput
	}
	switch result.Decision {
	case "update":
		if result.NextAction != "" && result.NextAction == strings.TrimSpace(result.NextAction) &&
			len(result.NextAction) <= 500 && (result.Content == nil || len(*result.Content) <= 8000) && !seen["disable"] && !seen["alarm_at"] {
			return result, nil
		}
	case "adjust_trigger":
		if !seen["next_action"] && !seen["content"] && (result.Disable && !seen["alarm_at"] || result.AlarmAt > 0 && !seen["disable"]) {
			return result, nil
		}
	case "false_positive":
		if len(seen) == 2 {
			return result, nil
		}
	}
	return result, errAnalyzerInvalidOutput
}
