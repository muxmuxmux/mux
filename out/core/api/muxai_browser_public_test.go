package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"most/core/muxai"
	"most/core/store"
	tb "most/core/toolbroker"
)

func TestMuxAIPublicBrowserBindsTypedSeedAndObservedLinks(t *testing.T) {
	browser := parsePublicBrowserIntent("Could you search the web for Acme Docs\nquoted private context", muxAIBrowserIntent{})
	if browser == nil || browser.action != "search_web" || !strings.HasSuffix(browser.start, "?q=Acme+Docs") {
		t.Fatalf("typed search did not produce an exact seed: %+v", browser)
	}
	for _, request := range []string{"Search for Acme Docs online", "Use the browser to search for Acme Docs"} {
		if parsed := parsePublicBrowserIntent(request, muxAIBrowserIntent{}); parsed == nil || parsed.start != browser.start {
			t.Errorf("explicit search phrasing did not get the same public seed: %q", request)
		}
	}
	for _, cmd := range []muxAIBrowserCommand{
		{Action: "search_web", Address: "https://example.org"},
		{Action: "open_web"},
		{Action: "follow_web", ElementRef: "web_unobserved"},
	} {
		if _, allowed := browser.begin(cmd); allowed {
			t.Fatalf("model supplied a destination without a matching grant: %+v", cmd)
		}
	}
	if _, allowed := browser.begin(muxAIBrowserCommand{Action: "search_web"}); !allowed {
		t.Fatal("browser could not use the exact user search")
	}
	browser.pending = false
	page := publicBrowserPage{URL: "https://example.org", Text: "Website copy", Links: []publicBrowserLink{{name: "Docs", address: "https://example.org/manual"}}}
	result, err := browser.result(page)
	if err != nil || !result.Sensitive || len(result.Records) != 2 ||
		result.Records[0].Trust != tb.TrustUntrusted || result.Records[1].Trust != tb.TrustUntrusted {
		t.Fatalf("public page must remain scoped untrusted data: %+v %v", result, err)
	}
	follow := muxAIBrowserCommand{Action: "follow_web", ElementRef: result.Records[1].ItemID}
	if target, allowed := browser.begin(follow); !allowed || target != "https://example.org/manual" {
		t.Fatalf("public result did not resolve its exact published link: %q", target)
	}
	browser.pending = false
	if _, allowed := browser.begin(follow); allowed {
		t.Fatal("used public reference could be replayed")
	}
	if parsePublicBrowserIntent("Find my contacts", muxAIBrowserIntent{}) != nil {
		t.Fatal("ordinary contact lookup should not become a web query")
	}
}

type publicBrowserFixtureTransport func(*http.Request) (*http.Response, error)

func (f publicBrowserFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestMuxAIPublicBrowserReadsOnlyBoundedTextAndPublicLinks(t *testing.T) {
	const raw = `<title>Public fixture</title><p>Visible text</p>
		<script>script-private-marker</script><form><p>form-private-marker</p></form>
		<div hidden>hidden-private-marker</div>
		<a class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.org%2Fmanual">Manual</a>
		<a class="result__a" href="https://router.local/admin">Local</a>
		<a class="result__a" href="http://example.org">Plain HTTP</a>
		<a href="https://example.org/navigation">Nonresult</a>`
	client := &http.Client{Transport: publicBrowserFixtureTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" {
			t.Fatalf("public request used credentials or non-read method: %s", req.Method)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/html"}},
			Body: io.NopCloser(strings.NewReader(raw)), Request: req}, nil
	})}
	page, err := fetchPublicBrowserPage(context.Background(), client, "https://html.duckduckgo.com/html/?q=fixture", true)
	if err != nil || page.Title != "Public fixture" || !strings.Contains(page.Text, "Visible text") ||
		strings.Contains(page.Text, "private-marker") || len(page.Links) != 1 || page.Links[0].address != "https://example.org/manual" {
		t.Fatalf("unexpected public browser snapshot: %+v %v", page, err)
	}
	for _, raw := range []string{"https://localhost", "https://127.0.0.1", "https://[::1]", "https://name.local",
		"https://user@example.org", "https://example.org:444", "http://example.org"} {
		if publicBrowserURL(raw) != nil {
			t.Errorf("unexpected public target: %s", raw)
		}
	}
}

func TestMuxAIPublicBrowserTurnHistoryStaysOutOfLaterPrivilegedTurn(t *testing.T) {
	c, _ := newBareCore(t)
	call(t, c, "app.visible", map[string]bool{"visible": true})
	const ordinary = "ordinary-history-fixture"
	const ask = "Search the web for public-query-fixture"
	const answer = "derived-public-answer-fixture"
	provider := &muxAIScript{replies: []func(http.ResponseWriter){
		sseText("fixture", answer),
		sseText("fixture", "Ordinary follow-up complete."),
	}}
	server := httptest.NewServer(http.HandlerFunc(provider.serve))
	defer server.Close()
	call(t, c, "muxai.add_endpoint", map[string]string{"label": "Fixture", "base_url": server.URL + "/v1", "model": "fixture", "key": "sk-test"})
	history, err := c.muxAIHistory()
	if err != nil {
		t.Fatal(err)
	}
	if err := history.Append(c.ctx, muxai.Item{ID: "earlier-user", Kind: muxai.KindUser, Trust: muxai.TrustUserInstruction, Text: ordinary}); err != nil {
		t.Fatal(err)
	}
	wait := func() {
		until(t, "Mux AI turn completion", func() bool {
			c.muxai.mu.Lock()
			defer c.muxai.mu.Unlock()
			return c.muxai.running == nil
		})
	}
	if _, _, err := c.startMuxAI(history, store.GlobalProfile, ask); err != nil {
		t.Fatal(err)
	}
	wait()
	visible, err := c.Store.ListItems(c.ctx, history.ConvID, 0, 20)
	if err != nil || len(visible) == 0 || !strings.Contains(string(visible[len(visible)-1].Payload), answer) {
		t.Fatalf("public answer was not kept in the visible chat: %v", err)
	}
	if _, _, err := c.startMuxAI(history, store.GlobalProfile, "Find contacts"); err != nil {
		t.Fatal(err)
	}
	wait()
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if len(provider.bodies) != 2 {
		t.Fatalf("expected a public and ordinary model call, got %d", len(provider.bodies))
	}
	var web struct {
		Tools []struct {
			Function struct {
				Name       string
				Parameters json.RawMessage
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.Unmarshal([]byte(provider.bodies[0]), &web); err != nil || len(web.Tools) != 1 ||
		web.Tools[0].Function.Name != "mux__browser" || strings.Contains(provider.bodies[0], ordinary) ||
		!strings.Contains(provider.bodies[0], ask) {
		t.Fatalf("public turn got the wrong tools or ordinary context: %+v %v", web.Tools, err)
	}
	for _, action := range []string{"search_web", "open_web", "follow_web"} {
		if !strings.Contains(string(web.Tools[0].Function.Parameters), `"`+action+`"`) {
			t.Errorf("public action %q is missing from the model's embedded tool schema", action)
		}
	}
	if strings.Contains(provider.bodies[1], answer) || strings.Contains(provider.bodies[1], ask) ||
		!strings.Contains(provider.bodies[1], ordinary) {
		t.Fatal("ordinary turn replayed public data or lost its eligible private history")
	}
}
