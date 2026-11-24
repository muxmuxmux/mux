package localmx

import (
	"encoding/json"
	"regexp"
	"strings"
)

// CallInfo describes a call item (chat-networks.md, "Incoming calls").
type CallInfo struct {
	State string `json:"state"` // "ringing", "missed", "ended", "rejected", "blocked" or "voicemail"
	Type  string `json:"type"`  // "voice" or "video"
	// Phone calls (phone.md) also say which way they went, how long they took, on which SIM and
	// with which number.
	Direction   string `json:"direction,omitempty"` // "incoming" or "outgoing"
	DurationSec int    `json:"duration,omitempty"`
	SIM         string `json:"sim,omitempty"`
	Number      string `json:"number,omitempty"`
}

// CallEventType is the event type of call items most adds itself, such as WhatsApp missed calls.
const CallEventType = "most.call"

type callContent struct {
	MsgType string `json:"msgtype"`
	Body    string `json:"body"`
	Action  *struct {
		Type     string `json:"type"`
		CallType string `json:"call_type"`
	} `json:"com.beeper.action_message"`
	State       string `json:"most.call_state"`
	Direction   string `json:"most.call_direction"`
	DurationSec int    `json:"most.call_duration"`
	SIM         string `json:"most.call_sim"`
	Number      string `json:"most.call_number"`
}

// telegramCallNotice matches the notice mautrix-telegram writes for messageActionPhoneCall, which
// carries no call action.
var telegramCallNotice = regexp.MustCompile(`^(Video call|Call) (missed|disconnected|ended|rejected)\b`)

// CallInfoOf reports whether an event is a call and what kind, from the connectors' call messages.
func CallInfoOf(evtType string, content []byte) *CallInfo {
	if evtType != "m.room.message" && evtType != CallEventType {
		return nil
	}
	var c callContent
	if json.Unmarshal(content, &c) != nil {
		return nil
	}
	body := strings.TrimSpace(c.Body)
	if c.Action != nil && c.Action.Type == "call" {
		info := &CallInfo{Type: "voice"}
		if c.Action.CallType == "video" || strings.Contains(strings.ToLower(body), "video") {
			info.Type = "video"
		}
		info.Direction, info.DurationSec, info.SIM, info.Number = c.Direction, c.DurationSec, c.SIM, c.Number
		lower := strings.ToLower(body)
		switch {
		case c.State != "":
			info.State = c.State
		case strings.Contains(lower, "missed"):
			info.State = "missed"
		case strings.HasPrefix(lower, "incoming") || strings.HasPrefix(lower, "started a"):
			// WhatsApp's CallOffer and Telegram's updatePhoneCall: the call is ringing.
			info.State = "ringing"
		default:
			info.State = "ended"
		}
		return info
	}
	if c.MsgType == "m.notice" {
		if m := telegramCallNotice.FindStringSubmatch(body); m != nil {
			info := &CallInfo{Type: "voice", State: m[2]}
			if m[1] == "Video call" {
				info.Type = "video"
			}
			if info.State == "disconnected" {
				info.State = "ended"
			}
			return info
		}
	}
	return nil
}

// CallSummary is the timeline text of a call item.
func CallSummary(info *CallInfo, original string) string {
	kind := "voice call"
	if info.Type == "video" {
		kind = "video call"
	}
	switch info.State {
	case "ringing":
		return "Incoming " + kind
	case "missed":
		return "Missed " + kind
	case "rejected":
		return "Declined " + kind
	default:
		if original != "" {
			return oneLine(original)
		}
		return strings.ToUpper(kind[:1]) + kind[1:]
	}
}
