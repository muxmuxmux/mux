package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"most/core/muxai"
	"most/core/store"
)

func TestMuxAICalendarNameReplyThroughTheCore(t *testing.T) {
	c, _ := newBareCore(t)
	c.cfg.AndroidHost, c.cfg.SteamAndroid = true, true
	c.broker = c.newBroker()
	writes := make(chan calendarWrite, 3)
	c.mcp.calendarWrite = func(w calendarWrite) (calendarWriteDone, error) {
		writes <- w
		return calendarWriteDone{OperationID: w.OperationID, Error: "unsupported"}, nil
	}
	script := &muxAIScript{replies: []func(http.ResponseWriter){
		sseText("m", "What should I call the new calendar?"),
		sseCall("m", "named", "mux__calendar_create", `{"title":"Project Work"}`),
		sseText("m", "Calendar outcome."),
	}}
	server := httptest.NewServer(http.HandlerFunc(script.serve))
	defer server.Close()
	call(t, c, "approval.policy.set", map[string]string{"group": "calendar", "decision": "allow"})
	call(t, c, "muxai.add_endpoint", map[string]string{"base_url": server.URL + "/v1", "model": "m", "key": "sk-test"})
	var opened struct {
		ConversationID int64 `json:"conversation_id"`
	}
	if err := json.Unmarshal(call(t, c, "muxai.open", nil), &opened); err != nil {
		t.Fatal(err)
	}
	submit := func(text string) {
		call(t, c, "channel.send", map[string]any{"conversation_id": opened.ConversationID, "profile_id": store.GlobalProfile, "text": text})
	}
	finished := func() bool {
		c.muxai.mu.Lock()
		defer c.muxai.mu.Unlock()
		return c.muxai.running == nil
	}
	submit("Create a calendar for me")
	until(t, "the assistant to ask for a name", finished)
	items := muxAIItems(t, c)
	if len(items) != 2 || items[1].Kind != muxai.KindAssistant ||
		!strings.Contains(items[1].Text, "What should I call the new calendar?") {
		t.Fatalf("expected the assistant to ask for a name, got %+v", items)
	}
	if len(writes) != 0 {
		t.Fatal("Calendar wrote before the user gave its name")
	}
	submit("Project Work")
	until(t, "the Calendar turn to finish", finished)
	if len(writes) != 1 {
		t.Fatalf("native host calls = %d, want one exact local calendar", len(writes))
	}
	if w := <-writes; w.Action != "create_local_calendar" || w.ProfileID != store.GlobalProfile || w.Title != "Project Work" {
		t.Fatalf("wrong Calendar request: %+v", w)
	}
	script.mu.Lock()
	defer script.mu.Unlock()
	if len(script.bodies) != 3 || !strings.Contains(script.bodies[0], `"name":"mux__calendar_create"`) ||
		!strings.Contains(script.bodies[0], `"name":"mux__calendar_event_create"`) {
		t.Fatalf("unexpected Calendar tool offers or name-question model traffic (%d calls)", len(script.bodies))
	}
}
