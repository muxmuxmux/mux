package muxai

import (
	"crypto/sha256"
	"encoding/json"
	"hash"
	"slices"
	"strings"
)

// ResponsesOutputAudit contains only fixed classifications. Output text,
// item identifiers, refusal contents, and digests remain in the stream.
type ResponsesOutputAudit struct {
	Path    string
	Failure string
}

type responsesTextPath struct {
	Output  int
	Content int
}

type responsesTextSection struct {
	Path responsesTextPath
	Sum  [sha256.Size]byte
}

type responsesOutputAudit struct {
	delta            hash.Hash
	deltaPath        responsesTextPath
	finalized        *responsesTextSection
	completed        *responsesTextSection
	snapshot         bool
	multiple         bool
	missingPath      bool
	malformedEvent   bool
	refusal          bool
	unexpectedAction bool
	unexpectedItem   bool
	incomplete       bool
}

func (a *responsesOutputAudit) observe(kind, data string) {
	switch kind {
	case "response.output_text.delta", "response.output_text.done":
		var frame struct {
			Output  *int   `json:"output_index"`
			Content *int   `json:"content_index"`
			Delta   string `json:"delta"`
			Text    string `json:"text"`
		}
		if json.Unmarshal([]byte(data), &frame) != nil {
			a.malformedEvent = true
			return
		}
		if frame.Output == nil || frame.Content == nil || *frame.Output < 0 || *frame.Content < 0 {
			a.missingPath = true
			return
		}
		path := responsesTextPath{Output: *frame.Output, Content: *frame.Content}
		if kind == "response.output_text.done" {
			section := responsesTextSection{Path: path, Sum: sha256.Sum256([]byte(frame.Text))}
			if a.finalized != nil && *a.finalized != section {
				if a.finalized.Path != path {
					a.multiple = true
				} else {
					a.malformedEvent = true
				}
			}
			a.finalized = &section
			return
		}
		if a.delta == nil {
			a.delta = sha256.New()
			a.deltaPath = path
		} else if a.deltaPath != path {
			a.multiple = true
		}
		_, _ = a.delta.Write([]byte(frame.Delta))
	case "response.output_item.added", "response.output_item.done":
		var frame struct {
			Item struct {
				Type string `json:"type"`
			} `json:"item"`
		}
		if json.Unmarshal([]byte(data), &frame) != nil {
			a.malformedEvent = true
			return
		}
		a.observeItemKind(frame.Item.Type)
	case "response.refusal.delta", "response.refusal.done":
		a.refusal = true
	case "response.incomplete":
		a.incomplete = true
	case "response.completed":
		a.observeCompletion(data)
	}
}

func (a *responsesOutputAudit) observeItemKind(kind string) {
	switch kind {
	case "", "message", "reasoning":
		return
	case "mcp_list_tools", "mcp_approval_request", "mcp_approval_response", "tool_search_output":
		a.unexpectedAction = true
	default:
		if strings.HasSuffix(kind, "_call") || strings.HasSuffix(kind, "_call_output") {
			a.unexpectedAction = true
		} else {
			a.unexpectedItem = true
		}
	}
}

func (a *responsesOutputAudit) observeCompletion(data string) {
	var frame struct {
		Response struct {
			Output []struct {
				Type    string `json:"type"`
				Role    string `json:"role"`
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"output"`
		} `json:"response"`
	}
	if json.Unmarshal([]byte(data), &frame) != nil {
		a.malformedEvent = true
		return
	}
	a.snapshot = frame.Response.Output != nil
	for outputIndex, item := range frame.Response.Output {
		a.observeItemKind(item.Type)
		if item.Type != "message" {
			continue
		}
		if item.Role != "assistant" {
			a.unexpectedItem = true
			continue
		}
		for contentIndex, part := range item.Content {
			switch part.Type {
			case "refusal":
				a.refusal = true
			case "output_text":
				if a.completed != nil {
					a.multiple = true
					continue
				}
				a.completed = &responsesTextSection{
					Path: responsesTextPath{Output: outputIndex, Content: contentIndex},
					Sum:  sha256.Sum256([]byte(part.Text)),
				}
			default:
				a.unexpectedItem = true
			}
		}
	}
}

func (a *responsesOutputAudit) result() ResponsesOutputAudit {
	result := ResponsesOutputAudit{Path: "responses_deltas_only"}
	switch {
	case a.unexpectedAction:
		result.Failure = "unexpected_tool_action"
	case a.refusal:
		result.Failure = "provider_refusal"
	case a.incomplete:
		result.Failure = "response_incomplete"
	case a.unexpectedItem:
		result.Failure = "unexpected_response_item"
	case a.multiple:
		result.Failure = "multiple_text_sections"
	case a.malformedEvent:
		result.Failure = "inconsistent_text_events"
	case a.missingPath:
		result.Failure = "missing_text_path"
	case a.delta == nil && (a.finalized != nil || a.completed != nil):
		result.Failure = "text_missing_from_deltas"
	case a.delta == nil:
		result.Failure = "no_assistant_text"
	case a.snapshot && a.completed == nil:
		result.Failure = "completion_missing_assistant_text"
	}
	if result.Failure != "" {
		result.Path = "responses_unverified"
		return result
	}
	deltaSum := a.delta.Sum(nil)
	for _, section := range []*responsesTextSection{a.finalized, a.completed} {
		if section != nil && (section.Path != a.deltaPath || !slices.Equal(section.Sum[:], deltaSum)) {
			return ResponsesOutputAudit{Path: "responses_unverified", Failure: "stream_text_mismatch"}
		}
	}
	if a.completed != nil {
		result.Path = "responses_completed_text_verified"
	} else if a.finalized != nil {
		result.Path = "responses_finalized_text_verified"
	}
	return result
}
