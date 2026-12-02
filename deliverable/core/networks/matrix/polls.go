//go:build goolm

package matrix

import (
	"encoding/json"
	"strings"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"
)

// Polls (matrix.md "Messages"): a poll's start is stored as a message, which localmx summarises
// as "Poll: <question>". Responses and ends go to routePollRelation.

// Poll event types, stable and unstable (MSC3381).
const (
	pollStart            = "m.poll.start"
	pollStartUnstable    = "org.matrix.msc3381.poll.start"
	pollResponse         = "m.poll.response"
	pollResponseUnstable = "org.matrix.msc3381.poll.response"
	pollEnd              = "m.poll.end"
	pollEndUnstable      = "org.matrix.msc3381.poll.end"
)

func isPollStart(t string) bool { return t == pollStart || t == pollStartUnstable }

func isPollRelation(t string) bool {
	switch t {
	case pollResponse, pollResponseUnstable, pollEnd, pollEndUnstable:
		return true
	}
	return false
}

// isShown reports whether an event becomes a message: a visible message or a poll's start.
func isShown(evt *event.Event) bool {
	return isMessage(evt) || (evt.StateKey == nil && isPollStart(evt.Type.Type))
}

// extensibleText reads an MSC1767 text block: a plain string, or a list of {body, mimetype}
// representations, preferring plain text.
func extensibleText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var list []struct {
		Body     string `json:"body"`
		MimeType string `json:"mimetype"`
	}
	if json.Unmarshal(raw, &list) != nil {
		return ""
	}
	out := ""
	for _, r := range list {
		b := strings.TrimSpace(r.Body)
		if b == "" {
			continue
		}
		if r.MimeType == "" || r.MimeType == "text/plain" {
			return b
		}
		if out == "" {
			out = b
		}
	}
	return out
}

// pollQuestion reads a poll start's question and answers, from the stable (m.poll) or the unstable
// (org.matrix.msc3381.poll.start) content.
func pollQuestion(raw []byte) (question string, answers []map[string]any, kind string, maxSelections int) {
	type text = map[string]json.RawMessage
	var v struct {
		Stable *struct {
			Question      text   `json:"question"`
			Answers       []text `json:"answers"`
			Kind          string `json:"kind"`
			MaxSelections int    `json:"max_selections"`
		} `json:"m.poll"`
		Unstable *struct {
			Question      text   `json:"question"`
			Answers       []text `json:"answers"`
			Kind          string `json:"kind"`
			MaxSelections int    `json:"max_selections"`
		} `json:"org.matrix.msc3381.poll.start"`
		Body string          `json:"body"`
		Text json.RawMessage `json:"m.text"`
	}
	if json.Unmarshal(raw, &v) != nil {
		return "", nil, "", 0
	}
	read := func(t text, keys ...string) string {
		for _, k := range keys {
			if s := extensibleText(t[k]); s != "" {
				return s
			}
		}
		return ""
	}
	idOf := func(t text, key string) string {
		var s string
		_ = json.Unmarshal(t[key], &s)
		return s
	}
	switch {
	case v.Unstable != nil:
		question, kind, maxSelections = read(v.Unstable.Question, "org.matrix.msc1767.text", "body", "m.text"), v.Unstable.Kind, v.Unstable.MaxSelections
		for _, a := range v.Unstable.Answers {
			answers = append(answers, map[string]any{"id": idOf(a, "id"), "org.matrix.msc1767.text": read(a, "org.matrix.msc1767.text", "body", "m.text")})
		}
	case v.Stable != nil:
		question, kind, maxSelections = read(v.Stable.Question, "m.text", "body"), v.Stable.Kind, v.Stable.MaxSelections
		for _, a := range v.Stable.Answers {
			answers = append(answers, map[string]any{"id": idOf(a, "m.id"), "org.matrix.msc1767.text": read(a, "m.text", "body")})
		}
	}
	if question == "" {
		question = strings.TrimSpace(v.Body)
	}
	if question == "" {
		question = extensibleText(v.Text)
	}
	return question, answers, kind, maxSelections
}

// pollMessage is the message stored for a poll's start: the poll's own event type and content,
// with the unstable poll block localmx reads filled in for a stable poll.
func pollMessage(evt *event.Event) *bridgev2.ConvertedMessage {
	raw := contentJSON(evt)
	question, answers, kind, maxSelections := pollQuestion(raw)
	extra := map[string]any{}
	_ = json.Unmarshal(raw, &extra)
	delete(extra, "m.relates_to")
	delete(extra, "m.new_content")
	if _, ok := extra[pollStartUnstable]; !ok {
		if kind == "m.disclosed" {
			kind = "org.matrix.msc3381.poll.disclosed"
		} else if kind == "m.undisclosed" {
			kind = "org.matrix.msc3381.poll.undisclosed"
		}
		extra[pollStartUnstable] = map[string]any{
			"question": map[string]any{"org.matrix.msc1767.text": question, "body": question},
			"answers":  answers, "kind": kind, "max_selections": maxSelections,
		}
	}
	return &bridgev2.ConvertedMessage{Parts: []*bridgev2.ConvertedMessagePart{{
		Type:    event.Type{Type: evt.Type.Type, Class: event.MessageEventType},
		Content: &event.MessageEventContent{Body: question},
		Extra:   extra,
	}}}
}

// pollEditPart is a poll's start as the replacement of a placeholder, which must stay a message:
// the poll's question as text, with the poll's content kept beside it.
func pollEditPart(evt *event.Event) *bridgev2.ConvertedMessagePart {
	part := pollMessage(evt).Parts[0]
	part.Type = event.EventMessage
	part.Content = &event.MessageEventContent{MsgType: event.MsgText, Body: strings.TrimSpace("Poll: " + part.Content.Body)}
	return part
}

// routePollRelation is where poll responses (votes) and ends (results) arrive, live and from
// history; key is the poll's chat. mux keeps no votes or results itself (matrix.md "Messages"):
// the connector's OnPollRelation hook receives them when set.
func (c *MatrixClient) routePollRelation(key networkid.PortalKey, evt *event.Event) {
	if hook := c.mc.OnPollRelation; hook != nil {
		hook(c.login, key, evt)
	}
}
