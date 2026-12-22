package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"most/core/muxai"
	"most/core/store"
)

func TestMuxAIGenericPageRejectsUnrecognizedRoutesAndExtraFields(t *testing.T) {
	c, _ := newBareCore(t)
	for _, tc := range []struct{ context, want string }{
		{`{"page":"generic","page_id":"external-app"}`, "invalid Mux AI page context"},
		{`{"page":"generic","page_id":"settings-supplied-by-caller"}`, "invalid Mux AI page context"},
		{`{"page":"generic","page_id":"accounts","conversation_id":47}`, "invalid Mux AI page context"},
		{`{"page":"generic","page_id":"accounts","page_label":"Private text"}`, "only its page kind and identifier"},
		{`{"page":"generic","page_id":"accounts","item_id":null}`, "only its page kind and identifier"},
		{`{"page":"calendar","page_id":"accounts"}`, "invalid Mux AI page context"},
	} {
		raw := json.RawMessage(`{"profile_id":"global","text":"What is this page for?","context":` + tc.context + `}`)
		if _, err := c.handleMuxAIAskFromPage(c.ctx, raw); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("generic frame %s: got %v, want %q", tc.context, err, tc.want)
		}
	}
}

func TestMuxAIGenericPageUsesFixedLabelAndRespectsVisibilityAndProfile(t *testing.T) {
	c, _ := newBareCore(t)
	page := muxAIPageReference{Page: "generic", PageID: "settings-privacy"}
	if err := page.validate(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.resolveMuxAIPage(c.ctx, store.GlobalProfile, page); !errors.Is(err, errMuxAIPageUnavailable) {
		t.Fatalf("outside Mux: %v", err)
	}
	call(t, c, "app.visible", map[string]bool{"visible": true})
	attachment, err := c.resolveMuxAIPage(c.ctx, store.GlobalProfile, page)
	if err != nil || !strings.HasSuffix(strings.TrimSpace(attachment.text), `{"page":"generic","page_id":"settings-privacy","page_label":"Privacy and security settings"}`) {
		t.Fatalf("unexpected generic label: %q, %v", attachment.text, err)
	}
	if _, err := c.resolveMuxAIPage(c.ctx, store.EverythingProfile, page); !errors.Is(err, errCompareProfile) {
		t.Fatalf("another profile: %v", err)
	}
	call(t, c, "approval.policy.set", map[string]string{"group": "read", "decision": "never"})
	if _, err := c.resolveMuxAIPage(c.ctx, store.GlobalProfile, page); err == nil || !strings.Contains(err.Error(), "read in its permissions") {
		t.Fatalf("disabled Read: %v", err)
	}
	call(t, c, "approval.policy.set", map[string]string{"group": "read", "decision": "allow"})
	call(t, c, "settings.set_privacy", map[string]bool{"incognito": true})
	if _, err := c.resolveMuxAIPage(c.ctx, store.GlobalProfile, page); err == nil || !strings.Contains(err.Error(), "Incognito") {
		t.Fatalf("Incognito: %v", err)
	}
}

func TestMuxAIGenericPageFrameIsTransientAndStopsWhenMuxLeavesForeground(t *testing.T) {
	c, _ := newBareCore(t)
	call(t, c, "app.visible", map[string]bool{"visible": true})
	script := &muxAIScript{replies: []func(http.ResponseWriter){
		func(w http.ResponseWriter) {
			c.setAppVisible(false)
			sseCall("fixture", "source", "mux__list_accounts", `{}`)(w)
		},
	}}
	srv := httptest.NewServer(http.HandlerFunc(script.serve))
	defer srv.Close()
	call(t, c, "muxai.add_endpoint", map[string]string{"label": "Fixture", "base_url": srv.URL + "/v1", "model": "fixture", "key": "sk-test"})
	call(t, c, "muxai.ask_from_page", map[string]any{
		"profile_id": store.GlobalProfile, "text": "What can I do here?",
		"context": map[string]string{"page": "generic", "page_id": "settings-privacy"},
	})
	until(t, "the generic page turn to stop", func() bool {
		c.muxai.mu.Lock()
		defer c.muxai.mu.Unlock()
		return c.muxai.running == nil
	})
	for _, item := range muxAIItems(t, c) {
		if item.Trust == muxai.TrustQuotedData || strings.Contains(item.Text, "Privacy and security settings") {
			t.Fatalf("page metadata stayed in history: %+v", item)
		}
	}
	script.mu.Lock()
	defer script.mu.Unlock()
	if len(script.bodies) != 1 || !strings.Contains(script.bodies[0], "mux__quoted_data") ||
		!strings.Contains(script.bodies[0], "Privacy and security settings") {
		t.Fatalf("expected only the first model frame to contain the generic context, got %d calls", len(script.bodies))
	}
}
