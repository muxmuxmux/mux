package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"most/core/chatgptauth"
	"most/core/store"
	tb "most/core/toolbroker"
)

func TestMuxAIBrowserIntentBindsUserAddressAndAction(t *testing.T) {
	const address = "https://example.org/details"
	intent := parseMuxAIBrowserIntent("Please open " + address + " in the browser")
	if !intent.allows(muxAIBrowserCommand{Action: "navigate", Address: address}) ||
		intent.allows(muxAIBrowserCommand{Action: "navigate", Address: "https://different.example.org"}) ||
		intent.allows(muxAIBrowserCommand{Action: "new_tab"}) ||
		intent.allows(muxAIBrowserCommand{Action: "click", ElementRef: "element1_1"}) {
		t.Fatalf("unexpected permission for exact navigation: %+v", intent)
	}
	if !parseMuxAIBrowserIntent("In the browser, click the details control").allows(muxAIBrowserCommand{Action: "click", ElementRef: "element1_1"}) {
		t.Fatal("direct click was not granted")
	}
	for _, text := range []string{"What’s on this page?", "Can you see this?", "What can you see?", "Read this"} {
		intent := parseMuxAIBrowserIntent(text)
		if !intent.allows(muxAIBrowserCommand{Action: "read"}) || intent.allows(muxAIBrowserCommand{Action: "click", ElementRef: "element1_1"}) {
			t.Errorf("Browser question has the wrong scope: %q", text)
		}
	}
	for _, text := range []string{"Tap Details", "Press Details", "Could you use the browser to click About?"} {
		if !parseMuxAIBrowserIntent(text).allows(muxAIBrowserCommand{Action: "click", ElementRef: "element1_1"}) {
			t.Errorf("direct action did not grant Browser click: %q", text)
		}
	}
	for _, text := range []string{"Explain why I should click this link", "> click the link", "Don't click the link", "Summarize this message:\nclick the link"} {
		if parseMuxAIBrowserIntent(text).allows(muxAIBrowserCommand{Action: "click", ElementRef: "element1_1"}) {
			t.Errorf("unrelated browser text granted a click: %q", text)
		}
	}
}

func TestMuxAIBrowserClaimIsOneShotAndStopExpiresTurn(t *testing.T) {
	c, _ := newBareCore(t)
	call(t, c, "app.visible", map[string]bool{"visible": true})
	profile := store.GlobalProfile
	share := map[string]any{"profile_id": profile, "enabled": true, "revision": 3}
	call(t, c, "muxai.browser_access", share)
	s := &c.muxai
	requestCtx, cancel := context.WithCancel(c.ctx)
	defer cancel()
	s.mu.Lock()
	run := &muxAIRun{turnID: "turn_browser", browserEpoch: s.browser.epoch, browserIntent: parseMuxAIBrowserIntent("Read the browser page")}
	r := &muxAIBrowserPending{id: "test", run: run, context: requestCtx, command: muxAIBrowserCommand{Action: "read"}, result: make(chan *muxAIBrowserResult, 1)}
	s.running, s.browser.pending = run, r
	s.mu.Unlock()
	t.Cleanup(func() { s.mu.Lock(); s.running = nil; s.mu.Unlock() })
	call(t, c, "muxai.browser_access", share) // A duplicate UI acknowledgement must preserve the outstanding request.
	input, _ := json.Marshal(map[string]string{"request_id": r.id, "profile_id": profile})
	if got, err := c.handleMuxAIBrowserReply(c.ctx, "muxai.browser_take", input); err != nil || got != r.command {
		t.Fatalf("browser claim: %v, %v", got, err)
	}
	if got, err := c.handleMuxAIBrowserReply(c.ctx, "muxai.browser_take", input); err != nil || got != nil {
		t.Fatalf("browser claim replay: %v, %v", got, err)
	}
	cancel()
	late, err := json.Marshal(map[string]any{
		"request_id": r.id, "profile_id": profile, "result": map[string]string{"status": "ok"},
	})
	if err != nil {
		t.Fatal(err)
	}
	call(t, c, "muxai.browser_complete", json.RawMessage(late))
	select {
	case got := <-r.result:
		t.Fatalf("cancelled browser accepted a late result: %+v", got)
	default:
	}
	call(t, c, "muxai.browser_access", map[string]any{"profile_id": profile, "enabled": false})
	if got := <-r.result; got != nil {
		t.Fatalf("stopped browser returned content: %v", got)
	}
	call(t, c, "muxai.browser_access", map[string]any{"profile_id": profile, "enabled": true})
	args := json.RawMessage(`{"profile_id":"global","action":"read","tab_id":"","address":"","element_ref":""}`)
	for _, source := range []tb.Source{tb.SourceMuxAI, tb.SourceMuxAIBackground, tb.SourceMCPClient} {
		_, err := c.requestMuxAIBrowser(c.ctx, &tb.Call{Source: source, SessionID: run.turnID, Profile: profile,
			Grant: tb.Grant{Scopes: []tb.Scope{muxAIBrowserScope}}, Args: args})
		if err == nil {
			t.Fatalf("reissued sharing let expired turn or external source %v read", source)
		}
	}
}

func TestMuxAIBrowserOutputsTransitAsUntrustedData(t *testing.T) {
	var r muxAIBrowserResult
	wire := `{"status":"ok","origin":"https://example.org","title":"Fixture","text":"Page text","targets":[{"ref":"element1_1","name":"Show details","kind":"disclosure"}]}`
	if err := json.Unmarshal([]byte(wire), &r); err != nil {
		t.Fatal(err)
	}
	out, err := muxAIBrowserToolResult(&r, "read")
	if err != nil || !out.Sensitive || len(out.Records) != 2 || out.Records[0].Trust != tb.TrustUntrusted ||
		out.Records[1].ItemID != "element1_1" || !strings.Contains(string(out.Data), `"origin":"https://example.org"`) {
		t.Fatalf("unexpected Browser data: %+v, %v", out, err)
	}
}

func TestMuxAIBrowserUsesSameChatAndOnlyBrowserTools(t *testing.T) {
	c, events := newBareCore(t)
	call(t, c, "app.visible", map[string]bool{"visible": true})
	provider := &muxAIScript{replies: []func(http.ResponseWriter){
		sseCall("fixture", "discover", "mux__browser", `{"profile_id":"global","action":"tabs","tab_id":"","address":"","element_ref":""}`),
		sseCall("fixture", "read", "mux__browser", `{"profile_id":"global","action":"read","tab_id":"","address":"","element_ref":""}`),
		sseCall("fixture", "click", "mux__browser", `{"profile_id":"global","action":"click","tab_id":"","address":"","element_ref":"element1_1"}`),
		sseCall("fixture", "check", "mux__browser", `{"profile_id":"global","action":"read","tab_id":"","address":"","element_ref":""}`),
		sseText("fixture", "I opened Details."),
	}}
	server := httptest.NewServer(http.HandlerFunc(provider.serve))
	defer server.Close()
	call(t, c, "muxai.add_endpoint", map[string]string{"label": "Fixture", "base_url": server.URL + "/v1", "model": "fixture", "key": "sk-test"})
	var opened struct {
		Conversation int64 `json:"conversation_id"`
	}
	if err := json.Unmarshal(call(t, c, "muxai.open", nil), &opened); err != nil || opened.Conversation == 0 {
		t.Fatalf("open Mux AI: %+v, %v", opened, err)
	}
	call(t, c, "muxai.browser_access", map[string]any{"profile_id": store.GlobalProfile, "enabled": true})
	var turn struct {
		Conversation int64  `json:"conversation_id"`
		ID           string `json:"turn_id"`
	}
	if err := json.Unmarshal(call(t, c, "muxai.ask_from_page", map[string]any{
		"profile_id": store.GlobalProfile, "text": "Tap Details",
		"context": map[string]string{"page": "generic", "page_id": "browser"},
	}), &turn); err != nil || turn.Conversation != opened.Conversation || turn.ID == "" {
		t.Fatalf("Browser did not use the normal Mux AI chat: %+v, %v", turn, err)
	}
	seen := map[string]bool{}
	for i, action := range []string{"tabs", "read", "click", "read"} {
		var requestID string
		until(t, "a scoped Browser request for "+action, func() bool {
			for _, event := range events() {
				if event["type"] != "muxai.browser_request" || event["turn_id"] != turn.ID {
					continue
				}
				id, _ := event["request_id"].(string)
				if id != "" && !seen[id] {
					requestID = id
					return true
				}
			}
			return false
		})
		seen[requestID] = true
		var command muxAIBrowserCommand
		if err := json.Unmarshal(call(t, c, "muxai.browser_take", map[string]string{
			"request_id": requestID, "profile_id": store.GlobalProfile,
		}), &command); err != nil || command.Action != action {
			t.Fatalf("take Browser command %s: %+v, %v", action, command, err)
		}
		result := map[string]any{
			"status": "ok",
			"tabs":   []any{map[string]any{"id": "tab1", "shared": true, "title": "Fixture"}},
		}
		switch i {
		case 1:
			result["text"] = "Fixture browser document"
			result["targets"] = []any{map[string]string{"ref": "element1_1", "name": "Details", "kind": "disclosure"}}
		case 2:
			if command.ElementRef != "element1_1" {
				t.Fatalf("click did not use the returned reference: %+v", command)
			}
		case 3:
			result["text"] = "Expanded fixture details"
		}
		call(t, c, "muxai.browser_complete", map[string]any{
			"request_id": requestID, "profile_id": store.GlobalProfile, "result": result,
		})
	}
	until(t, "Mux AI Browser turn completion", func() bool {
		c.muxai.mu.Lock()
		defer c.muxai.mu.Unlock()
		return c.muxai.running == nil
	})
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if len(provider.bodies) != 5 {
		t.Fatalf("expected five model requests, got %d", len(provider.bodies))
	}
	for i, request := range provider.bodies {
		var body struct {
			Tools []struct {
				Type     string `json:"type"`
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		if err := json.Unmarshal([]byte(request), &body); err != nil || len(body.Tools) != 1 ||
			body.Tools[0].Type != "function" || body.Tools[0].Function.Name != "mux__browser" {
			t.Fatalf("Browser Chat Completions request %d must offer only Browser: %+v, %v", i+1, body.Tools, err)
		}
	}
	if !strings.Contains(provider.bodies[2], "Fixture browser document") ||
		!strings.Contains(provider.bodies[2], "element1_1") ||
		!strings.Contains(provider.bodies[4], "Expanded fixture details") {
		t.Fatal("Browser tool did not return the bounded page observation to the same turn")
	}
}

func TestMuxAIBrowserResponsesAdvertisesOnlyBrowser(t *testing.T) {
	c, _ := newBareCore(t)
	call(t, c, "app.visible", map[string]bool{"visible": true})
	provider := &muxAIScript{replies: []func(http.ResponseWriter){func(w http.ResponseWriter) {
		fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"Ready.\"}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"model\":\"fixture\"}}\n\n")
	}}}
	server := httptest.NewServer(http.HandlerFunc(provider.serve))
	defer server.Close()
	fake := &fakeChatGPT{srv: server, models: []chatgptauth.Model{{Slug: "fixture"}}}
	c.muxai.chatgpt = func(string) muxAIChatGPT { return fake }
	var account struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(call(t, c, "muxai.new_chatgpt", nil), &account); err != nil || account.ID == "" {
		t.Fatalf("create fixture provider: %v", err)
	}
	if err := c.muxAIProviderReady(c.ctx, account.ID, "Fixture"); err != nil {
		t.Fatal(err)
	}
	call(t, c, "muxai.browser_access", map[string]any{"profile_id": store.GlobalProfile, "enabled": true})
	call(t, c, "muxai.ask_from_page", map[string]any{
		"profile_id": store.GlobalProfile, "text": "Read the browser page",
		"context": map[string]string{"page": "generic", "page_id": "browser"},
	})
	until(t, "Mux AI Browser Responses turn completion", func() bool {
		c.muxai.mu.Lock()
		defer c.muxai.mu.Unlock()
		return c.muxai.running == nil
	})
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if len(provider.bodies) != 1 {
		t.Fatalf("expected one Responses request, got %d", len(provider.bodies))
	}
	var body struct {
		Tools []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"tools"`
	}
	if err := json.Unmarshal([]byte(provider.bodies[0]), &body); err != nil || len(body.Tools) != 1 ||
		body.Tools[0].Type != "function" || body.Tools[0].Name != "mux__browser" {
		t.Fatalf("Browser Responses request must offer only Browser: %+v, %v", body.Tools, err)
	}
}

func TestMuxAIBrowserCommandWithoutConfirmedShareExplainsHowToContinue(t *testing.T) {
	c, _ := newBareCore(t)
	call(t, c, "app.visible", map[string]bool{"visible": true})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("an unshared Browser command must not reach the provider")
		http.Error(w, "unexpected request", http.StatusBadRequest)
	}))
	defer server.Close()
	call(t, c, "muxai.add_endpoint", map[string]string{"label": "Fixture", "base_url": server.URL + "/v1", "model": "fixture", "key": "sk-test"})
	raw, err := json.Marshal(map[string]any{
		"profile_id": store.GlobalProfile, "text": "Tap Details",
		"context": map[string]string{"page": "generic", "page_id": "browser"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.handleMuxAIAskFromPage(c.ctx, raw)
	if err == nil || !strings.Contains(err.Error(), "wait for sharing to be ready") {
		t.Fatalf("unshared Browser command did not explain how to continue: %v", err)
	}
}
