package muxai

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limit display data independently of answering, tool calls and usage.
const maxReasoningSummaryBytes = 8192
const maxReasoningSummaryParts = 16

// Summary support is explicit for these public API model families. A user-defined endpoint or
// subscription-preview request never gets the option.
func supportsOpenAIReasoningSummary(model string) bool {
	switch model {
	case "o4-mini", "gpt-5.4", "gpt-5.5", "gpt-6.3-astra":
		return true
	default:
		return false
	}
}

type responsesSummaryPart struct {
	output int
	part   int
}

type responsesReasoningSummaries struct {
	parts map[responsesSummaryPart]string
	last  string
}

type responsesSummaryText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type responsesSummaryItem struct {
	Type    string                 `json:"type"`
	Summary []responsesSummaryText `json:"summary"`
}

// observe accepts only the public display-summary channel. A done snapshot replaces its deltas.
// The output item and completed response also carry that snapshot, including on streams with no
// summary-specific events. Private content and encrypted reasoning are never decoded here.
func (s *responsesReasoningSummaries) observe(event, data string) (string, bool) {
	switch event {
	case "response.reasoning_summary_text.delta", "response.reasoning_summary_text.done",
		"response.reasoning_summary_part.done", "response.output_item.done", "response.completed":
	default:
		return "", false
	}
	var ev struct {
		ID       string               `json:"item_id"`
		Output   *int                 `json:"output_index"`
		Index    *int                 `json:"summary_index"`
		Delta    string               `json:"delta"`
		Text     *string              `json:"text"`
		Part     responsesSummaryText `json:"part"`
		Item     responsesSummaryItem `json:"item"`
		Response struct {
			Output []responsesSummaryItem `json:"output"`
		} `json:"response"`
	}
	if json.Unmarshal([]byte(data), &ev) != nil {
		return "", false
	}
	switch {
	case event == "response.completed":
		for i, item := range ev.Response.Output {
			s.setItem(i, item)
		}
	case ev.Output == nil:
		return "", false
	case event == "response.output_item.done":
		s.setItem(*ev.Output, ev.Item)
	case ev.Index == nil || ev.ID == "":
		return "", false
	default:
		key := responsesSummaryPart{*ev.Output, *ev.Index}
		switch event {
		case "response.reasoning_summary_text.delta":
			s.set(key, s.parts[key]+ev.Delta)
		case "response.reasoning_summary_text.done":
			if ev.Text != nil {
				s.set(key, *ev.Text)
			}
		case "response.reasoning_summary_part.done":
			if ev.Part.Type == "summary_text" {
				s.set(key, ev.Part.Text)
			}
		}
	}
	keys := make([]responsesSummaryPart, 0, len(s.parts))
	for k := range s.parts {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b responsesSummaryPart) int {
		if a.output != b.output {
			return a.output - b.output
		}
		return a.part - b.part
	})
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		if part := strings.TrimSpace(s.parts[k]); part != "" {
			parts = append(parts, part)
		}
	}
	snapshot := boundedReasoningSummary(strings.Join(parts, "\n\n"))
	changed := s.last != snapshot
	s.last = snapshot
	return snapshot, changed
}

func (s *responsesReasoningSummaries) setItem(output int, item responsesSummaryItem) {
	if item.Type != "reasoning" {
		return
	}
	for i, part := range item.Summary {
		if part.Type == "summary_text" {
			s.set(responsesSummaryPart{output, i}, part.Text)
		}
	}
}

func (s *responsesReasoningSummaries) set(key responsesSummaryPart, text string) {
	if key.output < 0 || key.output >= maxReasoningSummaryParts || key.part < 0 || key.part >= maxReasoningSummaryParts {
		return
	}
	if s.parts == nil {
		s.parts = make(map[responsesSummaryPart]string)
	}
	if _, ok := s.parts[key]; !ok && len(s.parts) == maxReasoningSummaryParts {
		return
	}
	s.parts[key] = boundedReasoningSummary(text)
}

func boundedReasoningSummary(text string) string {
	if len(text) > maxReasoningSummaryBytes {
		text = text[:maxReasoningSummaryBytes]
		for !utf8.ValidString(text) && len(text) > maxReasoningSummaryBytes-utf8.UTFMax {
			text = text[:len(text)-1]
		}
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, text)
}
