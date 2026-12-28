package muxai

import (
	"encoding/json"
	"errors"
	"strings"

	"most/core/prompts"
)

// Provider names use double underscores in place of dots. Calendar names also distinguish the
// model's operations while preserving the broker names used in approvals and stored history.
func wireName(name string) string {
	switch name {
	case "mux.calendar_create":
		return "mux__calendar_event_create"
	case "mux.calendar_create_local":
		return "mux__calendar_create"
	}
	return strings.ReplaceAll(name, ".", "__")
}

func registryName(w string) string {
	name := strings.ReplaceAll(w, "__", ".")
	switch name {
	case "mux.calendar_event_create":
		return "mux.calendar_create"
	case "mux.calendar_create":
		return "mux.calendar_create_local"
	}
	return name
}

// Host-generated pseudo tools. History items that are data but have no model-issued call (a
// compaction summary, a host card, quoted data the user attached) are sent as a completed call
// and result pair, so they always reach the model in a tool-result role and never as user or
// system text.
const (
	pseudoSummary = "mux.history_summary"
	pseudoCard    = "mux.host_card"
	pseudoQuoted  = "mux.quoted_data"
	// pseudoAttachment carries an attachment's extracted text, location or unreadable note.
	pseudoAttachment = "mux.attachment"
)

// wireMessage is the provider-neutral payload the adapters translate.
type wireMessage struct {
	role   string // user, assistant, call, result, attachment
	text   string
	callID string
	tool   string
	args   string
	output string
	// attach is the image or file part of an attachment message; text holds its envelope.
	attach *wireAttachment
}

// dataEnvelope is how every non-instruction text reaches the model. JSON encoding escapes quotes,
// markup and control characters, so data cannot close the envelope or pose as another role.
type dataEnvelope struct {
	Trust   Trust
	Kind    string
	Text    string
	Data    json.RawMessage
	Sources []string
	Model   string
	Error   bool
}

func envelope(e dataEnvelope) string {
	values := map[string]any{"trust": e.Trust}
	if e.Kind != "" {
		values["kind"] = e.Kind
	}
	if e.Text != "" {
		values["text"] = e.Text
	}
	if len(e.Data) != 0 {
		values["data"] = e.Data
	}
	if len(e.Sources) != 0 {
		values["sources"] = e.Sources
	}
	if e.Model != "" {
		values["model"] = e.Model
	}
	if e.Error {
		values["error"] = true
	}
	b, _ := prompts.JSON("tool-runtime/responses/wire-envelope.mustache", values)
	return string(b)
}

var errStandaloneEvidenceMix = errors.New("standalone evidence requires host instructions and no history, tools or reasoning summary")

func (r Request) validateStandaloneEvidence() error {
	if r.StandaloneEvidence != "" && (r.Instructions == "" || len(r.Items) != 0 || len(r.Tools) != 0 || r.ReasoningSummary) {
		return errStandaloneEvidenceMix
	}
	return nil
}

func (r Request) wireMessages() []wireMessage {
	if r.StandaloneEvidence != "" {
		quoted := envelope(dataEnvelope{Trust: TrustUntrustedData, Kind: "quoted", Text: r.StandaloneEvidence})
		return []wireMessage{{role: "user", text: quoted}}
	}
	return buildWire(r.Items)
}

// buildWire turns payload items into wire messages. Only TrustUserInstruction user items become
// user-role text. A user item with any other trust is quoted data.
func buildWire(items []Item) []wireMessage {
	var out []wireMessage
	for _, it := range items {
		switch it.Kind {
		case KindEvidence:
			if it.Trust == TrustUntrustedData {
				out = append(out, wireMessage{role: "user", text: envelope(dataEnvelope{Trust: TrustUntrustedData,
					Kind: "incoming_evidence", Data: nonEmptyJSON(it.Result)})})
			}
		case KindPersonalInstructions:
			if it.Trust == TrustQuotedData {
				out = append(out, pseudoPair(it.ID, pseudoQuoted, envelope(dataEnvelope{
					Trust: TrustQuotedData, Kind: "personal_instructions", Data: nonEmptyJSON(it.Result)}))...)
			}
		case KindUser:
			if it.Attachment != nil && it.Trust != TrustUserInstruction {
				out = append(out, attachmentWire(it)...)
				continue
			}
			if it.Trust == TrustUserInstruction {
				out = append(out, wireMessage{role: "user", text: it.Text})
				continue
			}
			out = append(out, pseudoPair(it.ID, pseudoQuoted, envelope(dataEnvelope{
				Trust: TrustQuotedData, Kind: "quoted", Text: it.Text}))...)
		case KindAssistant:
			if it.Text != "" {
				out = append(out, wireMessage{role: "assistant", text: it.Text})
			}
		case KindToolCall:
			out = append(out, wireMessage{role: "call", callID: it.CallID, tool: wireName(it.Tool),
				args: string(nonEmptyJSON(it.Args))})
		case KindToolResult:
			out = append(out, wireMessage{role: "result", callID: it.CallID, output: envelope(dataEnvelope{
				Trust: TrustUntrustedData, Kind: "tool_result", Data: nonEmptyJSON(it.Result), Error: it.IsError})})
		case KindCompaction:
			out = append(out, pseudoPair(it.ID, pseudoSummary, envelope(dataEnvelope{
				Trust: TrustModelSummary, Kind: "history_summary", Text: it.Text, Sources: it.Sources,
				Model: it.Model}))...)
		case KindCard:
			out = append(out, pseudoPair(it.ID, pseudoCard, envelope(dataEnvelope{
				Trust: cardTrust(it), Kind: "card", Text: it.Text, Data: it.Result}))...)
		}
	}
	return out
}

func pseudoPair(id, tool, output string) []wireMessage {
	callID := "host_" + id
	return []wireMessage{
		{role: "call", callID: callID, tool: wireName(tool), args: "{}"},
		{role: "result", callID: callID, output: output},
	}
}

func nonEmptyJSON(b json.RawMessage) json.RawMessage {
	if len(b) == 0 {
		return json.RawMessage("{}")
	}
	return b
}

func cardTrust(it Item) Trust {
	if it.Trust == "" || it.Trust == TrustUserInstruction {
		return TrustHostCard
	}
	return it.Trust
}
