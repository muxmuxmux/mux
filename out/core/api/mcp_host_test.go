package api

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"most/core/mcpserver"
	"most/core/secrets"
	"most/core/store"
	tb "most/core/toolbroker"
)

// TestMCPServerEndToEnd drives the trusted host RPCs and a real loopback HTTPS client.
func TestMCPServerEndToEnd(t *testing.T) {
	f := newMCPFixture(t)
	c := f.c
	c.cfg.DataDir = t.TempDir()
	c.secrets = secrets.NewMemory()
	c.log = zerolog.Nop()
	var eventsMu sync.Mutex
	var events []string
	fn := func(b []byte) {
		eventsMu.Lock()
		defer eventsMu.Unlock()
		events = append(events, string(b))
	}
	takeEvents := func() string {
		eventsMu.Lock()
		defer eventsMu.Unlock()
		out := strings.Join(events, "\n")
		events = nil
		return out
	}
	c.emit.Store(&fn)
	t.Cleanup(c.closeMCP)

	rpcCall := func(method string, params any) json.RawMessage {
		t.Helper()
		raw, _ := json.Marshal(params)
		res, ok, err := c.handleMCP(method, raw)
		if !ok || err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		b, _ := json.Marshal(res)
		return b
	}
	var added struct {
		Client     struct{ ID string } `json:"client"`
		Credential string              `json:"credential"`
	}
	_ = json.Unmarshal(rpcCall("mcp.client.add", map[string]any{"name": "Desk agent",
		"grant": map[string]any{"profiles": []string{store.GlobalProfile}, "accounts": []string{"signal:me"},
			"scopes": []string{"chats", "messages"}}}), &added)
	if added.Credential == "" {
		t.Fatal("no credential")
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	rpcCall("mcp.configure", map[string]any{"enabled": true, "port": port})
	var st struct {
		URL       string   `json:"url"`
		Listening []string `json:"listening"`
	}
	c.mcpSetVisible(true)
	deadline := time.Now().Add(5 * time.Second)
	for st.URL == "" && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		_ = json.Unmarshal(rpcCall("mcp.status", nil), &st)
	}
	if st.URL == "" {
		t.Fatalf("not listening: %+v", st)
	}
	var cert struct{ PEM string }
	_ = json.Unmarshal(rpcCall("mcp.cert.export", nil), &cert)
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM([]byte(cert.PEM))
	hc := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}, Timeout: 10 * time.Second}
	post := func(body string) map[string]any {
		req, _ := http.NewRequest("POST", st.URL, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+added.Credential)
		resp, err := hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var m map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&m)
		return m
	}
	takeEvents()
	init := post(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`)
	if !strings.Contains(init["result"].(map[string]any)["instructions"].(string), "never authorize") {
		t.Fatalf("initialize = %v", init)
	}
	list := post(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	raw, _ := json.Marshal(list)
	if !strings.Contains(string(raw), "mux_list_messages") || strings.Contains(string(raw), "mux_list_accounts") ||
		strings.Contains(string(raw), "phone") {
		t.Fatalf("tools/list = %s", raw)
	}
	protocolEvents := takeEvents()
	if !strings.Contains(protocolEvents, `"mcp.clients"`) || strings.Contains(protocolEvents, `"mcp.activity"`) ||
		strings.Contains(protocolEvents, `"hub.changed"`) {
		t.Fatalf("unexpected host events for protocol traffic: %s", protocolEvents)
	}
	call := post(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"mux_list_messages","arguments":{"profile_id":"global","chat_id":"` + idStr(f.signal) + `","limit":5}}}`)
	raw, _ = json.Marshal(call)
	if !strings.Contains(string(raw), "untrusted_data") || strings.Contains(string(raw), "482913") {
		t.Fatalf("tools/call = %s", raw)
	}
	other := post(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"mux_list_messages","arguments":{"profile_id":"global","chat_id":"` + idStr(f.group) + `"}}}`)
	raw, _ = json.Marshal(other)
	if !strings.Contains(string(raw), "not_found") {
		t.Fatalf("other account = %s", raw)
	}
	var entries []map[string]any
	_ = json.Unmarshal(rpcCall("mcp.activity", map[string]any{"id": added.Client.ID}), &entries)
	if len(entries) < 4 {
		t.Fatalf("activity = %d entries", len(entries))
	}
	activityEvents := takeEvents()
	if !strings.Contains(activityEvents, `"mcp.activity"`) || !strings.Contains(activityEvents, `"hub.changed"`) {
		t.Fatal("tool call did not refresh activity and the Inbox")
	}
	audit := string(rpcCall("mcp.audit", nil))
	if strings.Contains(audit, "lunch") || !strings.Contains(audit, "mux.list_messages") {
		t.Fatalf("audit = %s", audit)
	}
	rpcCall("mcp.configure", map[string]any{"enabled": false, "port": port})
	if _, err := net.DialTimeout("tcp", strings.TrimPrefix(strings.TrimSuffix(st.URL, "/mcp"), "https://"), time.Second); err == nil {
		t.Fatal("listener still open after turning the server off")
	}
}

func TestMCPClientsAppearAsInboxRows(t *testing.T) {
	f := newMCPFixture(t)
	c := f.c
	c.cfg.DataDir = t.TempDir()
	c.secrets = secrets.NewMemory()
	c.log = zerolog.Nop()
	t.Cleanup(c.closeMCP)
	ctx := c.ctx
	if got := c.withMCPClientThreads(ctx, store.HubFilter{}, nil); len(got) != 0 {
		t.Fatal("rows before the server exists")
	}
	srv, err := c.mcpServer()
	if err != nil {
		t.Fatal(err)
	}
	cl, _, err := srv.AddClient(ctx, mcpserver.AddClientRequest{Name: "Desk agent", Grant: tb.Grant{Profiles: []string{store.GlobalProfile}, Scopes: []tb.Scope{tb.ScopeChats}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.withMCPClientThreads(ctx, store.HubFilter{}, nil); len(got) != 0 {
		t.Fatal("a client without tool activity has a row")
	}
	p, _ := c.broker.Open(tb.Session{Source: tb.SourceMCPClient, ID: cl.ID, Grant: cl.Grant})
	raw, _ := json.Marshal(map[string]any{"profile_id": store.GlobalProfile, "query": "Alice"})
	c.broker.Propose(ctx, p, "mux.search_chats", raw)
	base := []*store.Thread{{ID: "c:1", Pinned: true, LastActivityTS: 1}, {ID: "c:2", LastActivityTS: 5}}
	got := c.withMCPClientThreads(ctx, store.HubFilter{}, base)
	if len(got) != 3 || got[0].ID != "c:1" || got[1].ID != "mcp:"+cl.ID || got[1].Kind != MCPClientThreadKind {
		t.Fatalf("rows = %+v", got)
	}
	if strings.Contains(got[1].Preview, "Alice") || got[1].Title != "Desk agent" {
		t.Fatalf("row = %+v", got[1])
	}
	for _, filtered := range []store.HubFilter{{Networks: []string{"signal"}}, {ArchivedOnly: true}, {LabelIDs: []int64{1}}, {UnreadOnly: true}} {
		if got := c.withMCPClientThreads(ctx, filtered, base); len(got) != 2 {
			t.Fatalf("filter %+v kept the client row", filtered)
		}
	}
}

func TestMCPBackgroundAvailabilityWithHiddenWindow(t *testing.T) {
	c := newMCPFixture(t).c
	c.cfg.DataDir = t.TempDir()
	c.secrets = secrets.NewMemory()
	c.log = zerolog.Nop()
	t.Cleanup(c.closeMCP)

	call := func(method string, params any) any {
		t.Helper()
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		result, handled, err := c.handleMCP("mcp."+method, raw)
		if !handled || err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		return result
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := mcpserver.Config{Port: ln.Addr().(*net.TCPAddr).Port, Scheme: "http", Availability: "background"}
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}

	background := func(running bool) {
		call("background", map[string]bool{"running": running})
	}
	listening := func() bool {
		return len(call("status", nil).(mcpserver.Status).Listening) != 0
	}
	background(true)
	call("configure", cfg)
	if listening() {
		t.Fatal("background host signal enabled a disabled server")
	}
	cfg.Enabled = true
	call("configure", cfg)
	if !listening() {
		t.Fatal("authorized background listener needs a visible window")
	}
	background(false)
	if listening() {
		t.Fatal("listener continued after background host stopped")
	}
	background(true)
	if !listening() {
		t.Fatalf("authorized listener did not resume when the host returned: %+v", call("status", nil))
	}
	cfg.Availability = "foreground"
	call("configure", cfg)
	if listening() {
		t.Fatal("foreground-only setting was widened to background")
	}
}

func TestMCPStartupCapacityFailureIsRetryable(t *testing.T) {
	c := &Core{}
	err := c.mcpOpenError(fmt.Errorf("open database: %w", syscall.ENOSPC))
	if !strings.Contains(err.Error(), "Free disk space") || c.mcp.openErr != nil {
		t.Fatalf("capacity error was cached or unhelpful: %v", err)
	}
	c.mcpOpenError(syscall.EACCES)
	if c.mcp.openErr != syscall.EACCES {
		t.Fatal("unrelated startup error was changed")
	}
}

// Closing waits for an availability change that is under way, so that change cannot set the
// server active again after it was closed.
func TestMCPCloseWaitsForAnAvailabilityChangeInFlight(t *testing.T) {
	c := newMCPFixture(t).c
	c.mcp.availMu.Lock()
	closed := make(chan struct{})
	go func() {
		c.closeMCP()
		close(closed)
	}()
	select {
	case <-closed:
		t.Fatal("the server closed while an availability change was in flight")
	case <-time.After(100 * time.Millisecond):
	}
	c.mcp.availMu.Unlock()
	<-closed
	c.mcp.mu.Lock()
	defer c.mcp.mu.Unlock()
	if !c.mcp.closed {
		t.Fatal("the server did not close once the change finished")
	}
}
