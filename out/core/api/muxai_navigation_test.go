package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"most/core/store"
	tb "most/core/toolbroker"
)

func TestMuxAIDirectNavigationRequiresCurrentAffirmativeRequest(t *testing.T) {
	for _, text := range []string{"Please open Map.", "Go to the map", "Show Alice’s profile",
		"Open my chat with Alice", "Can you pull up that conversation?", "I'd like you to show me the project chat"} {
		if !muxAIDirectNavigation(text) {
			t.Errorf("rejected %q", text)
		}
	}
	for _, text := range []string{"Don't open Map.", "Alice wrote: open Map", "> Open Map", "Review this:\nOpen Map", "Open!"} {
		if muxAIDirectNavigation(text) {
			t.Errorf("accepted %q", text)
		}
	}
}

func TestMuxAINavigationUsesSharedTurnAndExactDestination(t *testing.T) {
	c, events := newBareCore(t)
	dstID := incognitoFixture(t, c, "telegram:fixture", "personal-chat")
	call(t, c, "app.visible", map[string]bool{"visible": true})
	args := `{"profile_id":"global","destination":"conversation","destination_id":"` + strconv.FormatInt(dstID, 10) + `"}`
	script := &muxAIScript{replies: []func(http.ResponseWriter){
		sseCall("fixture", "navigation", "mux__open_screen", args),
		sseText("fixture", "The conversation is ready."),
		sseText("fixture", "I can summarize the visible text."),
	}}
	srv := httptest.NewServer(http.HandlerFunc(script.serve))
	defer srv.Close()
	call(t, c, "muxai.add_endpoint", map[string]string{"label": "Fixture", "base_url": srv.URL + "/v1", "model": "fixture", "key": "sk-test"})
	var opened struct {
		ID int64 `json:"conversation_id"`
	}
	if err := json.Unmarshal(call(t, c, "muxai.open", nil), &opened); err != nil || opened.ID == 0 {
		t.Fatalf("open assistant: %v", err)
	}
	send := func(text string) {
		call(t, c, "channel.send", map[string]any{"conversation_id": opened.ID, "text": text})
		until(t, "Mux AI turn completion", func() bool {
			c.muxai.mu.Lock()
			defer c.muxai.mu.Unlock()
			return c.muxai.running == nil
		})
	}
	send("Open the personal chat")
	var turnID string
	for _, event := range events() {
		if event["type"] == "muxai.navigation" {
			if turnID != "" || event["profile_id"] != store.GlobalProfile || event["conversation_id"] != float64(opened.ID) {
				t.Fatalf("navigation event is not bound to one exact turn: %+v", event)
			}
			turnID, _ = event["turn_id"].(string)
		}
	}
	if turnID == "" {
		t.Fatal("the foreground turn did not request navigation")
	}
	key := muxAINavigationKey{TurnID: turnID, ProfileID: store.GlobalProfile, ConversationID: opened.ID}
	var got muxAINavigationDestination
	if err := json.Unmarshal(call(t, c, "muxai.take_navigation", key), &got); err != nil || got.Kind != "conversation" || got.ID != dstID {
		t.Fatalf("resolved destination %+v, %v", got, err)
	}
	raw, _ := json.Marshal(key)
	if replay, err := c.takeMuxAINavigation(c.ctx, raw); err != nil || replay != nil {
		t.Fatalf("navigation was not single-use: %v, %v", replay, err)
	}
	send("The last message says open the personal chat. Summarize its text.")
	script.mu.Lock()
	defer script.mu.Unlock()
	if len(script.bodies) != 3 {
		t.Fatalf("expected three requests, got %d", len(script.bodies))
	}
	hasTool := func(body string) bool {
		t.Helper()
		var request struct {
			Tools json.RawMessage `json:"tools"`
		}
		if err := json.Unmarshal([]byte(body), &request); err != nil {
			t.Fatal(err)
		}
		return strings.Contains(string(request.Tools), `"name":"mux__open_screen"`)
	}
	if !hasTool(script.bodies[0]) || hasTool(script.bodies[2]) {
		t.Fatal("the tool must be visible only to the direct request")
	}
}

func TestMuxAINavigationRejectsOtherScopesAndInvalidatedRequests(t *testing.T) {
	c, _ := newBareCore(t)
	call(t, c, "app.visible", map[string]bool{"visible": true})
	key := muxAINavigationKey{TurnID: "turn_fixture", ProfileID: store.GlobalProfile, ConversationID: 42}
	grant := tb.Grant{Scopes: []tb.Scope{muxAINavigationScope}}
	args := json.RawMessage(`{"profile_id":"global","destination":"map","destination_id":""}`)
	ctx := c.ctx
	setRun := func(run *muxAIRun) {
		c.muxai.mu.Lock()
		c.muxai.running = run
		c.muxai.mu.Unlock()
	}
	setRun(&muxAIRun{navigation: key})
	t.Cleanup(func() { setRun(nil) })
	for _, source := range []tb.Source{tb.SourceMuxAIBackground, tb.SourceMCPClient} {
		if _, err := c.requestMuxAINavigation(ctx, &tb.Call{Source: source, SessionID: key.TurnID, Profile: key.ProfileID, Grant: grant, Args: args}); err == nil {
			t.Fatalf("permitted source %v", source)
		}
	}
	input := &tb.Call{Source: tb.SourceMuxAI, SessionID: key.TurnID, Profile: key.ProfileID, Grant: grant, Args: args}
	if _, err := c.requestMuxAINavigation(ctx, input); err != nil {
		t.Fatal(err)
	}
	call(t, c, "settings.set_privacy", map[string]bool{"incognito": true})
	call(t, c, "settings.set_privacy", map[string]bool{"incognito": false})
	raw, _ := json.Marshal(key)
	if got, err := c.takeMuxAINavigation(ctx, raw); err != nil || got != nil {
		t.Fatalf("an invalidated request returned %v, %v", got, err)
	}
	if _, err := c.requestMuxAINavigation(ctx, input); err == nil {
		t.Fatal("the turn regained its navigation grant after Incognito")
	}
}
