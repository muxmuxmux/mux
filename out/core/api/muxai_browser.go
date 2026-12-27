package api

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"time"

	"most/core/prompts"
	tb "most/core/toolbroker"
)

const muxAIBrowserScope tb.Scope = "app.browser"
const muxAIBrowserToolName = "mux.browser"
const muxAIBrowserDeadline = 8 * time.Second

var browserTabReference = regexp.MustCompile(`^tab[1-9][0-9]{0,9}$`)
var browserElementReference = regexp.MustCompile(`^element[1-9][0-9]{0,9}_[1-9][0-9]?$`)
var browserSubject = regexp.MustCompile(`\b(browser|tabs?|pages?|sites?|websites?|links?|screen)\b`)
var browserPointer = regexp.MustCompile(`\b(this|here|visible|you see)\b`)

// This grant comes only from the typed first line of the current foreground turn. A shared
// viewport gives the assistant data, while the user's verb limits which actions the turn can take.
type muxAIBrowserIntent struct {
	actions map[string]bool
	address string
}

func parseMuxAIBrowserIntent(text string) muxAIBrowserIntent {
	first, _, _ := strings.Cut(text, "\n")
	line := strings.Join(strings.Fields(strings.ToLower(first)), " ")
	mentionsBrowser := browserSubject.MatchString(line)
	for _, start := range []string{"please ", "can you ", "could you ", "would you ", "please ",
		"in the browser, ", "in browser, ", "use the browser to ", "use browser to "} {
		line = strings.TrimPrefix(line, start)
	}
	var address string
	for _, word := range strings.Fields(first) {
		word = strings.Trim(word, "<>\"'.,!;)")
		u, err := url.Parse(word)
		if err == nil && u.Scheme == "https" && u.User == nil && u.Hostname() != "" && len(word) <= 2048 {
			if address != "" && address != word {
				address = ""
				break
			}
			address = word
		}
	}
	verb, _, _ := strings.Cut(line, " ")
	verb = strings.TrimRight(verb, "?!.:")
	var actions []string
	switch verb {
	case "read", "summarize", "inspect", "describe", "show", "what", "what's", "what’s", "whats",
		"find", "view", "list", "see", "look", "check", "search", "tell", "explain":
		if mentionsBrowser || browserPointer.MatchString(line) {
			actions = []string{"tabs", "read"}
		}
	case "click", "tap", "press", "follow":
		actions = []string{"tabs", "read", "click"}
	case "open", "navigate", "visit":
		switch {
		case address != "":
			actions = []string{"tabs", "read", "navigate"}
		case strings.Contains(line, "tab"):
			actions = []string{"tabs", "read", "new_tab", "select_tab"}
		case strings.Contains(line, "link"):
			actions = []string{"tabs", "read", "click"}
		}
	case "new":
		if strings.HasPrefix(line, "new tab") {
			actions = []string{"tabs", "new_tab"}
		}
	case "switch", "select":
		if mentionsBrowser {
			actions = []string{"tabs", "select_tab", "read"}
		}
	case "close":
		if strings.Contains(line, "tab") {
			actions = []string{"tabs", "close_tab"}
		}
	case "reload", "refresh":
		actions = []string{"reload", "read"}
	case "scroll":
		if strings.Contains(line, " up") {
			actions = []string{"read", "scroll_up"}
		} else {
			actions = []string{"read", "scroll_down"}
		}
	case "go":
		switch {
		case strings.HasPrefix(line, "go back"):
			actions = []string{"read", "back"}
		case strings.HasPrefix(line, "go forward"):
			actions = []string{"read", "forward"}
		case address != "":
			actions = []string{"read", "navigate"}
		}
	case "back", "forward":
		actions = []string{"read", verb}
	}
	intent := muxAIBrowserIntent{actions: make(map[string]bool, len(actions)), address: address}
	for _, a := range actions {
		intent.actions[a] = true
	}
	return intent
}

type muxAIBrowserCommand struct {
	Action     string `json:"action"`
	TabID      string `json:"tab_id"`
	Address    string `json:"address"`
	ElementRef string `json:"element_ref"`
}

func (i muxAIBrowserIntent) allows(cmd muxAIBrowserCommand) bool {
	if !i.actions[cmd.Action] {
		return false
	}
	switch cmd.Action {
	case "select_tab", "close_tab":
		return browserTabReference.MatchString(cmd.TabID) && cmd.Address == "" && cmd.ElementRef == ""
	case "navigate":
		return i.address != "" && cmd.Address == i.address && cmd.TabID == "" && cmd.ElementRef == ""
	case "click":
		return browserElementReference.MatchString(cmd.ElementRef) && cmd.Address == "" && cmd.TabID == ""
	default:
		return cmd.TabID == "" && cmd.Address == "" && cmd.ElementRef == ""
	}
}

type muxAIBrowserAccess struct {
	profile  string
	revision uint64
	epoch    uint64
	pending  *muxAIBrowserPending
}

type muxAIBrowserPending struct {
	id      string
	run     *muxAIRun
	context context.Context
	command muxAIBrowserCommand
	taken   bool
	result  chan *muxAIBrowserResult
}

type muxAIBrowserResult struct {
	Status string `json:"status"`
	Tabs   []struct {
		ID     string `json:"id"`
		Active bool   `json:"active"`
		Shared bool   `json:"shared"`
		Title  string `json:"title"`
	} `json:"tabs"`
	Origin  string `json:"origin"`
	Title   string `json:"title"`
	Text    string `json:"text"`
	Targets []struct {
		Ref  string `json:"ref"`
		Name string `json:"name"`
		Kind string `json:"kind"`
	} `json:"targets"`
}

func (s *muxAIBrowserAccess) reset() {
	if s.pending != nil {
		s.pending.result <- nil
		s.pending = nil
	}
	s.profile = ""
	s.revision = 0
	s.epoch++
}

func (c *Core) registerMuxAIBrowserTool() {
	prompt := prompts.MustTool("mux__browser")
	c.muxAIBroker().MustRegister(tb.RegistryMux, tb.Tool{
		Name: muxAIBrowserToolName, Title: "Use Browser", Group: tb.GroupRead,
		Interactive: true, Scopes: []tb.Scope{muxAIBrowserScope},
		Annotations: tb.Annotations{ReadOnly: true},
		Description: prompt.Description, Input: prompt.Input, Run: c.requestMuxAIBrowser,
	})
}

func (c *Core) setMuxAIBrowserAccess(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		Profile  string `json:"profile_id"`
		Enabled  bool   `json:"enabled"`
		Revision uint64 `json:"revision"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	if in.Enabled && (in.Profile == "" || !c.muxAINavigationAvailable(ctx, in.Profile)) {
		return nil, tb.Errorf(tb.ErrDenied, "Open Browser in the current profile to share a tab.")
	}
	s := &c.muxai
	s.mu.Lock()
	defer s.mu.Unlock()
	if (!in.Enabled && s.browser.profile != in.Profile) ||
		(in.Enabled && s.browser.profile == in.Profile && s.browser.revision == in.Revision) {
		return nil, nil
	}
	s.browser.reset()
	if in.Enabled {
		s.browser.profile, s.browser.revision = in.Profile, in.Revision
	}
	return nil, nil
}

func (c *Core) requestMuxAIBrowser(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		Profile string `json:"profile_id"`
		muxAIBrowserCommand
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	s := &c.muxai
	denied := tb.Errorf(tb.ErrDenied, "Share a Browser tab and directly ask for this action in the current chat.")
	if in.Profile != call.Profile || call.Source != tb.SourceMuxAI || !call.Grant.HasScope(muxAIBrowserScope) ||
		!c.muxAINavigationAvailable(ctx, in.Profile) {
		return nil, denied
	}
	if publicBrowserCommand(in.Action) {
		return c.requestPublicBrowser(ctx, call, in.muxAIBrowserCommand)
	}
	s.mu.Lock()
	run := s.running
	if run == nil || run.turnID != call.SessionID || run.browserEpoch != s.browser.epoch ||
		s.browser.profile != in.Profile || !run.browserIntent.allows(in.muxAIBrowserCommand) {
		s.mu.Unlock()
		return nil, denied
	}
	if s.browser.pending != nil {
		s.mu.Unlock()
		return nil, tb.Errorf(tb.ErrBusy, "Wait for the current Browser action to finish.")
	}
	if in.Action == "click" {
		if run.browserClicked {
			s.mu.Unlock()
			return nil, tb.Errorf(tb.ErrDenied, "Ask for the next click directly in the chat.")
		}
		run.browserClicked = true
	}
	wait, cancel := context.WithTimeout(ctx, muxAIBrowserDeadline)
	defer cancel()
	r := &muxAIBrowserPending{id: newMuxAIRandom(), run: run, context: wait, command: in.muxAIBrowserCommand, result: make(chan *muxAIBrowserResult, 1)}
	s.browser.pending = r
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.browser.pending == r {
			s.browser.pending = nil
		}
		s.mu.Unlock()
	}()
	c.publish(map[string]any{"type": "muxai.browser_request", "request_id": r.id, "profile_id": in.Profile, "turn_id": run.turnID})
	select {
	case result := <-r.result:
		s.mu.Lock()
		current := s.running == run && s.browser.profile == in.Profile && s.browser.epoch == run.browserEpoch
		if current && in.Action == "click" && result != nil && result.Status == "stale_reference" {
			// The app rejected the reference before handing anything to the browser engine.
			run.browserClicked = false
		}
		s.mu.Unlock()
		if !current || result == nil || ctx.Err() != nil || !c.muxAINavigationAvailable(ctx, in.Profile) {
			return nil, denied
		}
		return muxAIBrowserToolResult(result, in.Action)
	case <-wait.Done():
		return nil, tb.Errorf(tb.ErrTimeout, "The Browser workspace didn’t confirm this action.")
	}
}

func muxAIBrowserToolResult(r *muxAIBrowserResult, action string) (*tb.Result, error) {
	out := &tb.Result{Sensitive: true}
	var links []tb.Record
	if action == "read" && r.Status == "ok" {
		title, _ := clip(r.Title, 160)
		body, truncated := clip(r.Text, 6000)
		out.Records = []tb.Record{{Kind: "browser_page", Trust: tb.TrustUntrusted,
			Subject: title, Body: body, BodyTruncated: truncated}}
		for _, target := range r.Targets {
			if len(links) == 20 {
				break
			}
			if !browserElementReference.MatchString(target.Ref) || (target.Kind != "link" && target.Kind != "disclosure" && target.Kind != "menu") {
				continue
			}
			name, _ := clip(target.Name, 160)
			links = append(links, tb.Record{Kind: "browser_" + target.Kind, Trust: tb.TrustUntrusted,
				ItemID: target.Ref, Subject: name})
		}
		out.Records = append(out.Records, links...)
	}
	var tabs []any
	for _, tab := range r.Tabs {
		if len(tabs) == 8 {
			break
		}
		if browserTabReference.MatchString(tab.ID) {
			tabs = append(tabs, map[string]any{"id": tab.ID, "active": tab.Active, "shared": tab.Shared})
			if action == "tabs" {
				name, _ := clip(tab.Title, 160)
				out.Records = append(out.Records, tb.Record{Kind: "browser_tab", Trust: tb.TrustUntrusted, ItemID: tab.ID, Subject: name})
			}
		}
	}
	status := r.Status
	switch status {
	case "ok", "loading", "stopped", "tab_limit", "tab_unavailable", "no_history", "no_page", "share_tab",
		"stale_document", "stale_reference", "page_not_ready", "page_unavailable", "address_unavailable":
	default:
		status = "unavailable"
	}
	data := map[string]any{"status": status, "tabs": tabs}
	switch status {
	case "share_tab":
		data["message"] = "Show the tab in Browser and choose Share with Mux AI."
	case "page_not_ready", "loading":
		data["message"] = "Wait for Browser to finish loading before reading or clicking."
	case "stale_reference":
		data["message"] = "Read the visible page again for fresh references before clicking."
	case "stale_document":
		data["message"] = "The document changed during this action. Check Browser before acting again."
	case "page_unavailable":
		data["message"] = "Open the shared Browser tab to check that the page is ready. Sign-in pages cannot be read."
	}
	if origin, err := url.Parse(r.Origin); action == "read" && err == nil && origin.Scheme == "https" &&
		origin.Hostname() != "" && origin.User == nil && origin.Path == "" && !origin.ForceQuery && origin.RawQuery == "" && origin.Fragment == "" {
		data["origin"] = origin.String()
	}
	var err error
	out.Data, err = json.Marshal(data)
	return out, err
}

func (c *Core) handleMuxAIBrowserReply(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	var in struct {
		ID      string              `json:"request_id"`
		Profile string              `json:"profile_id"`
		Result  *muxAIBrowserResult `json:"result"`
	}
	if len(raw) > 48_000 {
		return nil, tb.Errorf(tb.ErrInvalidArgument, "The Browser result is too large.")
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	if !c.muxAINavigationAvailable(ctx, in.Profile) {
		return nil, nil
	}
	s := &c.muxai
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.browser.pending
	if r == nil || r.id != in.ID || r.context.Err() != nil || s.running != r.run ||
		s.browser.profile != in.Profile || s.browser.epoch != r.run.browserEpoch {
		return nil, nil
	}
	if method == "muxai.browser_take" && !r.taken {
		r.taken = true
		return r.command, nil
	}
	if method == "muxai.browser_complete" && r.taken && in.Result != nil {
		s.browser.pending = nil
		r.result <- in.Result
	}
	return nil, nil
}
