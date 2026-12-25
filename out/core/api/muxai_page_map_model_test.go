package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"most/core/chatgptauth"
	"most/core/muxai"
	"most/core/store"
)

// The first turn of a ChatGPT sign-in saves the plan's default model on the provider. That is not
// the user choosing another provider, so a map image sent as that first turn reaches the model.
func TestMuxAIPageMapImageIsSentOnAChatGPTSignInsFirstTurn(t *testing.T) {
	c, _ := newBareCore(t)
	c.github.mu.Lock()
	c.github.foreground = true
	c.github.mu.Unlock()
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	script := &muxAIScript{replies: []func(http.ResponseWriter){func(w http.ResponseWriter) {
		fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"Map reply\"}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"model\":\"gpt-plan-default\",\"usage\":{\"input_tokens\":3,\"output_tokens\":1}}}\n\n")
	}}}
	srv := httptest.NewServer(http.HandlerFunc(script.serve))
	defer srv.Close()
	fake := &fakeChatGPT{srv: srv, models: []chatgptauth.Model{{Slug: "gpt-plan-default", DisplayName: "Plan default"}}}
	c.muxai.chatgpt = func(string) muxAIChatGPT { return fake }
	// A sign-in records the provider with no model.
	if err := c.muxAIProviderReady(c.ctx, "muxai:00000000000000cc", "alice@example.com"); err != nil {
		t.Fatal(err)
	}
	latitude, longitude, zoom := 40.1, -74.2, 9.2
	mapPage := muxAIPageReference{Page: "map", Viewport: &muxAIMapViewport{Latitude: &latitude, Longitude: &longitude, Zoom: &zoom}}
	body, err := json.Marshal(map[string]any{"profile_id": store.GlobalProfile, "text": "Read this map", "context": mapPage, "map_png": picture.Bytes()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.handleMuxAIAskFromPage(c.ctx, body); err != nil {
		t.Fatal(err)
	}
	until(t, "the end of the map turn", func() bool {
		c.muxai.mu.Lock()
		running := c.muxai.running != nil
		c.muxai.mu.Unlock()
		return !running && len(muxAIItems(t, c)) >= 2
	})
	items := muxAIItems(t, c)
	if len(items) != 2 || items[1].Kind != muxai.KindAssistant || items[1].Text != "Map reply" {
		t.Fatalf("the map turn ended with %q instead of the reply", items[len(items)-1].Text)
	}
	script.mu.Lock()
	defer script.mu.Unlock()
	if len(script.bodies) != 1 || !strings.Contains(script.bodies[0], `"model":"gpt-plan-default"`) ||
		!strings.Contains(script.bodies[0], base64.StdEncoding.EncodeToString(picture.Bytes())) {
		t.Fatal("the map image did not reach the model with the plan's default model")
	}
}
