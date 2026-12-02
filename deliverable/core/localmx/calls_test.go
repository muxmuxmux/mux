package localmx

import (
	"encoding/json"
	"testing"
)

// A Telegram group voice chat starting never rings; its end carries the length
// (chat-networks.md "Incoming calls").
func TestTelegramGroupCallNeverRings(t *testing.T) {
	started := []byte(`{"msgtype":"m.notice","body":"Started a video chat","com.beeper.action_message":{"type":"call","call_type":"video"}}`)
	info := CallInfoOf("m.room.message", started)
	if info == nil || info.State != "group" {
		t.Fatalf("a group voice chat starting: %+v", info)
	}
	ended := []byte(`{"msgtype":"m.notice","body":"Ended the video chat (1 hour, 2 minutes and 3 seconds)","com.beeper.action_message":{"type":"call","call_type":"video"}}`)
	if info = CallInfoOf("m.room.message", ended); info == nil || info.State != "group" || info.DurationSec != 3723 {
		t.Fatalf("a group voice chat ending: %+v", info)
	}
	ring := []byte(`{"msgtype":"m.notice","body":"Started a call","com.beeper.action_message":{"type":"call","call_type":"voice"}}`)
	if info = CallInfoOf("m.room.message", ring); info == nil || info.State != "ringing" {
		t.Fatalf("a 1:1 call still rings: %+v", info)
	}
}

// Telegram's call notice keeps its length.
func TestTelegramCallNoticeLength(t *testing.T) {
	info := CallInfoOf("m.room.message", []byte(`{"msgtype":"m.notice","body":"Video call ended (2 minutes and 5 seconds)"}`))
	if info == nil || info.State != "ended" || info.Type != "video" || info.DurationSec != 125 {
		t.Fatalf("%+v", info)
	}
	if info = CallInfoOf("m.room.message", []byte(`{"msgtype":"m.notice","body":"Call missed"}`)); info == nil || info.State != "missed" || info.DurationSec != 0 {
		t.Fatalf("%+v", info)
	}
}

// A connector's call event is stored with the structured call fields the hub and the timeline
// read, and the fields it already had are kept.
func TestCallEventsGetTheStructuredFields(t *testing.T) {
	raw := []byte(`{"msgtype":"m.notice","body":"Video call missed"}`)
	m, ok := MapEvent("m.room.message", raw, "")
	call := CallInfoOf("m.room.message", raw)
	if !ok || m.Kind != "call" || call == nil {
		t.Fatalf("not a call: %+v", m)
	}
	var got map[string]any
	if err := json.Unmarshal(WithCallFields(raw, call), &got); err != nil {
		t.Fatal(err)
	}
	action, _ := got["com.beeper.action_message"].(map[string]any)
	if got["most.call_state"] != "missed" || action["type"] != "call" || action["call_type"] != "video" || got["body"] != "Video call missed" {
		t.Fatalf("%v", got)
	}
	kept := []byte(`{"msgtype":"m.notice","body":"Missed voice call","most.call_state":"rejected","com.beeper.action_message":{"type":"call","call_type":"voice"}}`)
	if err := json.Unmarshal(WithCallFields(kept, &CallInfo{State: "missed", Type: "video"}), &got); err != nil {
		t.Fatal(err)
	}
	action, _ = got["com.beeper.action_message"].(map[string]any)
	if got["most.call_state"] != "rejected" || action["call_type"] != "voice" {
		t.Fatalf("existing fields are kept: %v", got)
	}
	// Re-reading the stored event gives the same call.
	if again := CallInfoOf("m.room.message", WithCallFields(raw, call)); again == nil || again.State != "missed" || again.Type != "video" {
		t.Fatalf("%+v", again)
	}
}

// The meta fork's Messenger call messages carry their state, so they ring or record as such
// whatever Messenger's own text says.
func TestMessengerCallMessages(t *testing.T) {
	ring := []byte(`{"msgtype":"m.notice","body":"Video chat","most.call_state":"ringing","com.beeper.action_message":{"type":"call","call_type":"video"}}`)
	if info := CallInfoOf("m.room.message", ring); info == nil || info.State != "ringing" || info.Type != "video" {
		t.Fatalf("ringing: %+v", info)
	}
	ended := []byte(`{"msgtype":"m.notice","body":"Voice call ended (1 minute and 5 seconds)","most.call_state":"ended","most.call_duration":65,"com.beeper.action_message":{"type":"call","call_type":"voice"}}`)
	if info := CallInfoOf("m.room.message", ended); info == nil || info.State != "ended" || info.DurationSec != 65 {
		t.Fatalf("ended: %+v", info)
	}
	if m, ok := MapEvent("m.room.message", ring, ""); !ok || m.Kind != "call" || m.Summary != "Incoming video call" {
		t.Fatalf("mapped: %+v", m)
	}
}
