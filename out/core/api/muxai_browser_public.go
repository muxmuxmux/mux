package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
	tb "most/core/toolbroker"
)

const publicBrowserSearchHost = "html.duckduckgo.com"
const publicBrowserPageLimit = 6
const publicBrowserLinkLimit = 20
const publicBrowserBytes = 1 << 20

// A public turn starts from the user's own words. Model output cannot set the
// search terms, copy contents of other Mux tools into a request, or supply URLs.
type publicBrowserTurn struct {
	action, start string
	profile       string
	matter        *followupTurnSession
	visits        int
	pending       bool
	links         map[string]string
}

func (s *publicBrowserTurn) checkMatter(ctx context.Context) error {
	if s.matter == nil {
		return nil
	}
	return s.matter.checkAccess(ctx)
}

func parsePublicBrowserIntent(text string, browser muxAIBrowserIntent) *publicBrowserTurn {
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line := strings.Join(strings.Fields(first), " ")
	for _, prefix := range []string{"please ", "can you ", "could you ", "would you ", "please "} {
		if strings.HasPrefix(strings.ToLower(line), prefix) {
			line = line[len(prefix):]
		}
	}
	lower := strings.ToLower(line)
	if query := publicBrowserSearchQuery(line, lower); query != "" && len(query) <= 400 && !strings.HasPrefix(query, "!") {
		return &publicBrowserTurn{action: "search_web", start: "https://" + publicBrowserSearchHost + "/html/?" + url.Values{"q": {query}}.Encode()}
	}
	if browser.actions["navigate"] && publicBrowserURL(browser.address) != nil {
		return &publicBrowserTurn{action: "open_web", start: browser.address}
	}
	for _, prefix := range []string{"read ", "summarize ", "check ", "look at "} {
		if strings.HasPrefix(lower, prefix+"https://") && publicBrowserURL(browser.address) != nil {
			return &publicBrowserTurn{action: "open_web", start: browser.address}
		}
	}
	return nil
}

func publicBrowserSearchQuery(line, lower string) string {
	for _, prefix := range []string{"search the web for ", "search the internet for ", "search online for ", "look up online ", "look up on the web ",
		"use the browser to search for ", "use browser to search for "} {
		if strings.HasPrefix(lower, prefix) {
			return line[len(prefix):]
		}
	}
	for _, prefix := range []string{"search for ", "look up ", "find ", "research "} {
		if !strings.HasPrefix(lower, prefix) {
			continue
		}
		for _, suffix := range []string{" online", " on the web", " on the internet"} {
			if len(line) > len(prefix)+len(suffix) && strings.HasSuffix(lower, suffix) {
				return line[len(prefix) : len(line)-len(suffix)]
			}
		}
	}
	return ""
}

func publicBrowserURL(raw string) *url.URL {
	if len(raw) > 2048 {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return nil
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if !strings.Contains(host, ".") || net.ParseIP(host) != nil {
		return nil
	}
	suffix := host[strings.LastIndex(host, ".")+1:]
	switch suffix {
	case "local", "localhost", "internal", "lan", "home", "invalid", "test", "onion":
		return nil
	}
	u.Fragment, u.RawFragment = "", ""
	return u
}

func (s *publicBrowserTurn) begin(cmd muxAIBrowserCommand) (string, bool) {
	if s.visits >= publicBrowserPageLimit || s.pending || cmd.TabID != "" || cmd.Address != "" {
		return "", false
	}
	var target string
	if s.visits == 0 && cmd.Action == s.action && cmd.ElementRef == "" {
		target = s.start
	} else if cmd.Action == "follow_web" {
		target = s.links[cmd.ElementRef]
	}
	if target == "" {
		return "", false
	}
	s.visits++
	s.pending = true
	if cmd.Action == "follow_web" {
		delete(s.links, cmd.ElementRef)
	}
	return target, true
}

type publicBrowserPage struct {
	URL       string              `json:"url"`
	Title     string              `json:"title"`
	Text      string              `json:"text"`
	Action    string              `json:"action,omitempty"`
	Loading   bool                `json:"loading,omitempty"`
	Error     string              `json:"error,omitempty"`
	Truncated bool                `json:"-"`
	Links     []publicBrowserLink `json:"-"`
}

type publicBrowserLink struct{ name, address string }

func (s *publicBrowserTurn) result(page publicBrowserPage) (*tb.Result, error) {
	out := &tb.Result{Sensitive: true, Truncated: page.Truncated}
	out.Records = append(out.Records, tb.Record{Kind: "browser_page", Trust: tb.TrustUntrusted,
		Subject: page.Title, Body: page.Text, BodyTruncated: page.Truncated, LocalLink: page.URL})
	if s.links == nil {
		s.links = make(map[string]string)
	}
	for _, link := range page.Links {
		ref := "web_" + newMuxAIRandom()
		s.links[ref] = link.address
		out.Records = append(out.Records, tb.Record{Kind: "browser_link", Trust: tb.TrustUntrusted,
			Subject: link.name, ItemID: ref, LocalLink: link.address})
	}
	return out, out.SetData(map[string]string{"status": "ok", "source_url": page.URL})
}

func (c *Core) requestPublicBrowser(ctx context.Context, call *tb.Call, cmd muxAIBrowserCommand) (*tb.Result, error) {
	denied := tb.Errorf(tb.ErrDenied, "Use the search or address from this request, then choose a link from its results.")
	s := &c.muxai
	s.mu.Lock()
	run := s.running
	if run == nil || run.turnID != call.SessionID || run.publicBrowser == nil || run.publicBrowser.profile != call.Profile {
		s.mu.Unlock()
		return nil, denied
	}
	browser := run.publicBrowser
	target, ok := browser.begin(cmd)
	s.mu.Unlock()
	if !ok {
		return nil, denied
	}
	defer func() {
		s.mu.Lock()
		browser.pending = false
		s.mu.Unlock()
	}()
	if err := browser.checkMatter(ctx); err != nil {
		return nil, denied
	}
	client := publicWebsiteClient()
	search := cmd.Action == "search_web"
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 4 || publicBrowserURL(req.URL.String()) == nil ||
			(search && req.URL.Hostname() != publicBrowserSearchHost) {
			return errors.New("public site redirect not allowed")
		}
		return nil
	}
	readCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	host := publicBrowserURL(target).Hostname()
	publishPage := func(page publicBrowserPage) {
		page.Action = cmd.Action
		c.publish(map[string]any{"type": "muxai.browser_public_page", "profile_id": call.Profile, "turn_id": call.SessionID, "page": page})
	}
	publishPage(publicBrowserPage{URL: target, Title: host, Loading: true})
	page, err := fetchPublicBrowserPage(readCtx, client, target, search)
	if ctx.Err() != nil || !c.muxAINavigationAvailable(ctx, call.Profile) || browser.checkMatter(ctx) != nil {
		return nil, denied
	}
	s.mu.Lock()
	if s.running != run || run.publicBrowser != browser {
		s.mu.Unlock()
		return nil, denied
	}
	if err != nil {
		s.mu.Unlock()
		const message = "Browser couldn’t read that public page. Try another source."
		publishPage(publicBrowserPage{URL: target, Title: host, Error: message})
		return nil, tb.Errorf(tb.ErrUnavailable, message)
	}
	result, err := browser.result(page)
	s.mu.Unlock()
	publishPage(page)
	return result, err
}

func fetchPublicBrowserPage(ctx context.Context, client *http.Client, target string, search bool) (publicBrowserPage, error) {
	address := publicBrowserURL(target)
	if address == nil {
		return publicBrowserPage{}, errors.New("public site address not allowed")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return publicBrowserPage{}, err
	}
	req.Header.Set("Accept", "text/html, application/xhtml+xml, text/plain")
	response, err := client.Do(req)
	if err != nil {
		return publicBrowserPage{}, err
	}
	defer response.Body.Close()
	kind, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if response.StatusCode != http.StatusOK || (kind != "text/html" && kind != "application/xhtml+xml" && kind != "text/plain") {
		return publicBrowserPage{}, errors.New("public page did not provide text")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, publicBrowserBytes+1))
	if err != nil || len(data) > publicBrowserBytes {
		return publicBrowserPage{}, errors.New("public page exceeds the response limit")
	}
	actual := publicBrowserURL(response.Request.URL.String())
	if actual == nil {
		return publicBrowserPage{}, errors.New("public page address not allowed")
	}
	page := publicBrowserPage{URL: actual.String(), Title: actual.Hostname()}
	if kind == "text/plain" {
		page.Text, page.Truncated = clip(strings.ToValidUTF8(string(data), " "), 12_000)
		return page, nil
	}
	return extractPublicBrowserPage(page, actual, string(data), search)
}

func extractPublicBrowserPage(page publicBrowserPage, base *url.URL, data string, search bool) (publicBrowserPage, error) {
	doc, err := html.Parse(strings.NewReader(data))
	if err != nil {
		return page, err
	}
	var body strings.Builder
	visited := make(map[string]bool)
	var walk func(*html.Node, int)
	walk = func(n *html.Node, depth int) {
		if depth > 100 {
			return
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "noscript", "iframe", "template", "form", "svg", "math", "object":
				return
			case "title":
				if n.FirstChild != nil && n.FirstChild.Type == html.TextNode {
					page.Title, _ = clip(strings.Join(strings.Fields(n.FirstChild.Data), " "), 160)
				}
				return
			}
			for _, attr := range n.Attr {
				if attr.Key == "hidden" || (attr.Key == "aria-hidden" && attr.Val == "true") {
					return
				}
			}
		}
		start := body.Len()
		if n.Type == html.TextNode {
			text := strings.Join(strings.Fields(n.Data), " ")
			if text != "" {
				if body.Len() != 0 {
					body.WriteByte(' ')
				}
				body.WriteString(text)
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, depth+1)
		}
		if n.Type == html.ElementNode && n.Data == "a" && len(page.Links) < publicBrowserLinkLimit &&
			(!search || publicBrowserSearchResult(n)) {
			var href string
			for _, attr := range n.Attr {
				if attr.Key == "href" {
					href = attr.Val
					break
				}
			}
			target := publicBrowserLinkURL(base, href, search)
			name, _ := clip(strings.TrimSpace(body.String()[start:]), 160)
			if target != "" && name != "" && !visited[target] {
				visited[target] = true
				page.Links = append(page.Links, publicBrowserLink{name: name, address: target})
			}
		}
		if n.Type == html.ElementNode && body.Len() > start {
			switch n.Data {
			case "p", "li", "article", "div", "h1", "h2", "h3", "section", "pre":
				body.WriteByte('\n')
			}
		}
	}
	walk(doc, 0)
	if search && len(page.Links) == 0 {
		return page, errors.New("search results could not be read")
	}
	page.Text, page.Truncated = clip(strings.TrimSpace(body.String()), 12_000)
	return page, nil
}

func publicBrowserSearchResult(n *html.Node) bool {
	for _, attr := range n.Attr {
		if attr.Key == "class" {
			for _, class := range strings.Fields(attr.Val) {
				if class == "result__a" {
					return true
				}
			}
		}
	}
	return false
}

func publicBrowserLinkURL(base *url.URL, href string, search bool) string {
	if href == "" || strings.HasPrefix(href, "#") || len(href) > 3500 {
		return ""
	}
	link, err := base.Parse(href)
	if err != nil {
		return ""
	}
	if search && (link.Hostname() == "duckduckgo.com" || link.Hostname() == publicBrowserSearchHost) && link.Path == "/l/" {
		link, err = url.Parse(link.Query().Get("uddg"))
		if err != nil {
			return ""
		}
	}
	if allowed := publicBrowserURL(link.String()); allowed != nil && allowed.String() != base.String() {
		return allowed.String()
	}
	return ""
}

func (c *Core) stopPublicBrowser(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		Profile string `json:"profile_id"`
		Turn    string `json:"turn_id"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	if c.checkCompareProfile(ctx, in.Profile) != nil {
		return nil, nil
	}
	s := &c.muxai
	s.mu.Lock()
	run := s.running
	if run == nil || run.turnID != in.Turn || run.publicBrowser == nil || run.publicBrowser.profile != in.Profile {
		s.mu.Unlock()
		return nil, nil
	}
	run.publicBrowser = nil
	s.mu.Unlock()
	run.cancel()
	return nil, nil
}

func publicBrowserCommand(action string) bool {
	switch action {
	case "search_web", "open_web", "follow_web":
		return true
	default:
		return false
	}
}
