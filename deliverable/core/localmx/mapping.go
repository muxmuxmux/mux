package localmx

import (
	"encoding/json"
	"strings"
)

// Mapped is what an incoming Matrix event becomes in the store.
type Mapped struct {
	Kind         string // item kind: "message" or "call"
	Summary      string // one-line text for lists
	RelatesTo    string // target event ID for edits, reactions and redactions
	RelationType string // "", "edit", "reaction" or "redaction"
	MediaURL     string // mxc URI of attached media, if any
	ReplyTo      string // event ID this message replies to, if any
}

type relatesTo struct {
	RelType   string `json:"rel_type"`
	EventID   string `json:"event_id"`
	Key       string `json:"key"`
	InReplyTo *struct {
		EventID string `json:"event_id"`
	} `json:"m.in_reply_to"`
	// IsFallingBack marks a thread message's m.in_reply_to as the fallback to the thread's latest
	// message rather than a real reply.
	IsFallingBack bool `json:"is_falling_back"`
}

type msgContent struct {
	MsgType  string `json:"msgtype"`
	Body     string `json:"body"`
	FileName string `json:"filename"`
	URL      string `json:"url"`
	File     *struct {
		URL string `json:"url"`
	} `json:"file"`
	RelatesTo  *relatesTo      `json:"m.relates_to"`
	NewContent json.RawMessage `json:"m.new_content"`
	Voice      json.RawMessage `json:"org.matrix.msc3245.voice"`
	Redacts    string          `json:"redacts"`
	// A Meta XMA or CTA card (Marketplace offers, shipping updates): mautrix-meta keeps its text in
	// these extra fields and puts a file name or the card's link in the body.
	CardTitle   string `json:"com.beeper.meta.full_post_title"`
	CardCaption string `json:"com.beeper.meta.caption_body_text"`
	Poll        *struct {
		Question struct {
			Text string `json:"org.matrix.msc1767.text"`
			Body string `json:"body"`
		} `json:"question"`
	} `json:"org.matrix.msc3381.poll.start"`
}

// MapEvent turns a Matrix event (as emitted by a bridgev2 connector) into an item, or reports that the
// event is not an item (state, receipts, message status, …). redacts is the event-level redaction target.
func MapEvent(evtType string, content []byte, redacts string) (Mapped, bool) {
	var c msgContent
	if len(content) > 0 {
		if err := json.Unmarshal(content, &c); err != nil {
			return Mapped{}, false
		}
	}
	m := Mapped{Kind: "message"}
	switch evtType {
	case "m.reaction":
		if c.RelatesTo == nil || c.RelatesTo.EventID == "" {
			return Mapped{}, false
		}
		m.RelationType, m.RelatesTo, m.Summary = "reaction", c.RelatesTo.EventID, c.RelatesTo.Key
		return m, true
	case "m.room.redaction":
		target := redacts
		if target == "" {
			target = c.Redacts
		}
		if target == "" {
			return Mapped{}, false
		}
		m.RelationType, m.RelatesTo = "redaction", target
		return m, true
	case "m.room.message", "m.sticker", CallEventType:
		if c.RelatesTo != nil && c.RelatesTo.RelType == "m.replace" && c.RelatesTo.EventID != "" {
			m.RelationType, m.RelatesTo = "edit", c.RelatesTo.EventID
			var nc msgContent
			if len(c.NewContent) > 0 && json.Unmarshal(c.NewContent, &nc) == nil {
				m.Summary = summarize(evtType, &nc)
			} else {
				m.Summary = summarize(evtType, &c)
			}
			return m, true
		}
		m.Summary = summarize(evtType, &c)
		if call := CallInfoOf(evtType, content); call != nil {
			m.Kind, m.Summary = "call", CallSummary(call, c.Body)
		}
		m.MediaURL = c.URL
		if m.MediaURL == "" && c.File != nil {
			m.MediaURL = c.File.URL
		}
		if c.RelatesTo != nil && c.RelatesTo.InReplyTo != nil {
			m.ReplyTo = c.RelatesTo.InReplyTo.EventID
		}
		// A thread message without a real reply quotes the thread's first message, so a Slack
		// thread reads in its channel's timeline (chat-networks.md "Slack").
		if c.RelatesTo != nil && c.RelatesTo.RelType == "m.thread" && c.RelatesTo.EventID != "" &&
			(c.RelatesTo.IsFallingBack || m.ReplyTo == "") {
			m.ReplyTo = c.RelatesTo.EventID
		}
		return m, true
	case "org.matrix.msc3381.poll.start", "m.poll.start":
		q := ""
		if c.Poll != nil {
			q = c.Poll.Question.Text
			if q == "" {
				q = c.Poll.Question.Body
			}
		}
		if q == "" {
			q = c.Body
		}
		m.Summary = strings.TrimSpace("Poll: " + q)
		return m, true
	default:
		// Unknown timeline events with a text fallback still show up.
		if c.Body != "" && !strings.HasPrefix(evtType, "m.room.") && !strings.Contains(evtType, "message_send_status") {
			m.Summary = oneLine(c.Body)
			return m, true
		}
		return Mapped{}, false
	}
}

func summarize(evtType string, c *msgContent) string {
	if card := CardText(c.CardTitle, c.CardCaption); card != "" {
		return card
	}
	caption := ""
	if c.FileName != "" && c.Body != c.FileName {
		caption = oneLine(c.Body)
	}
	withCaption := func(label string) string {
		if caption != "" {
			return label + ": " + caption
		}
		return label
	}
	if evtType == "m.sticker" {
		if c.Body != "" {
			return "Sticker " + oneLine(c.Body)
		}
		return "Sticker"
	}
	switch c.MsgType {
	case "m.emote":
		return "* " + oneLine(c.Body)
	case "m.image":
		return withCaption("Photo")
	case "m.video":
		return withCaption("Video")
	case "m.audio":
		if len(c.Voice) > 0 {
			return "Voice message"
		}
		return withCaption("Audio")
	case "m.file":
		name := c.FileName
		if name == "" {
			name = c.Body
		}
		return strings.TrimSpace("File: " + oneLine(name))
	case "m.location":
		// The body is the place's name or address when the sender gave one.
		if body := oneLine(c.Body); body != "" && body != "Location" && !strings.HasPrefix(body, "geo:") {
			return "Location: " + body
		}
		return withCaption("Location")
	default:
		return oneLine(c.Body)
	}
}

// CardText is the readable text of a Meta card: its title and its caption, or "" when it has none.
func CardText(title, caption string) string {
	title, caption = strings.TrimSpace(title), strings.TrimSpace(caption)
	switch {
	case title != "" && caption != "" && caption != title:
		return title + "\n" + caption
	case title != "":
		return title
	default:
		return caption
	}
}

// oneLine trims the text; list rows clip it to one line themselves.
func oneLine(s string) string {
	return strings.TrimSpace(s)
}
