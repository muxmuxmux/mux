package mcpserver

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/mattn/go-sqlite3"

	tb "most/core/toolbroker"
)

const startupFixtureDriver = "mcp-storage-startup-fixture"

var startupFixtureOnce sync.Once

func TestMCPStorageFullAtStartup(t *testing.T) {
	startupFixtureOnce.Do(func() {
		sql.Register(startupFixtureDriver, &sqlite3.SQLiteDriver{ConnectHook: func(c *sqlite3.SQLiteConn) error {
			_, err := c.Exec("PRAGMA max_page_count = 1", nil)
			return err
		}})
	})
	db, err := OpenDB(context.Background(), startupFixtureDriver, ":memory:")
	if db != nil || !IsStorageFull(err) {
		t.Fatalf("OpenDB under a one-page cap: db=%v, error=%v", db != nil, err)
	}
	if !IsStorageFull(fmt.Errorf("write certificate: %w", syscall.ENOSPC)) || IsStorageFull(syscall.EACCES) {
		t.Fatal("capacity error classification is incorrect")
	}
}

func TestMCPStorageFullPreservesConfigAndAuthenticatedReads(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c, credential := e.addClient(readGrant)
	// Configure the actual listener on loopback using the same host availability path.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Enabled: true, Port: port, Scheme: schemeHTTP, Availability: "background"}
	if _, err := e.s.Apply(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	st := e.s.SetActive(true)
	t.Cleanup(e.s.Close)
	if st.URL == "" || st.BindError != "" {
		t.Fatalf("background listener: %+v", st)
	}
	e.s.db.sql.SetMaxOpenConns(1)
	var pages int
	if err := e.s.db.sql.QueryRow("PRAGMA page_count").Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.db.sql.Exec(fmt.Sprintf("PRAGMA max_page_count = %d", pages)); err != nil {
		t.Fatal(err)
	}

	// Force settings and activity to need new pages. No actual disk is filled.
	next := cfg
	next.Enabled = false
	next.Interface = strings.Repeat("a", 64<<10)
	if _, err := e.s.Apply(ctx, next); !IsStorageFull(err) || !strings.Contains(err.Error(), "Free disk space") {
		t.Fatalf("expected actionable SQLITE_FULL from settings: %v", err)
	}
	if got := e.s.Status(); got.Config != cfg || got.URL != st.URL {
		t.Fatalf("failed save changed running config: %+v", got)
	}
	e.s.Observe(tb.Activity{Source: tb.SourceMCPClient, SessionID: c.ID, Time: time.Now(), Phase: tb.PhaseRequest,
		Tool: "mux.search_chats", Args: json.RawMessage(`{"query":"` + strings.Repeat("fixture", 16<<10) + `"}`)})
	if got := e.s.Status(); got.StorageError != storageWriteNotice {
		t.Fatalf("failed activity write was not visible: %+v", got)
	}
	hc := &http.Client{Timeout: 3 * time.Second}
	t.Cleanup(hc.CloseIdleConnections)
	req, err := http.NewRequest(http.MethodPost, st.URL, strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"mux_search_chats","arguments":{"profile_id":"global"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+credential)
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var rpc struct {
		Result *struct {
			IsError           bool            `json:"isError"`
			StructuredContent json.RawMessage `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rpc); err != nil ||
		resp.StatusCode != http.StatusOK || rpc.Result == nil || rpc.Result.IsError ||
		!strings.Contains(string(rpc.Result.StructuredContent), `"chats"`) {
		t.Fatalf("authenticated tool read: status=%v, result=%+v, error=%v", resp.Status, rpc.Result, err)
	}
	raw, err := e.s.db.meta(ctx, "config")
	var persisted Config
	if err != nil || json.Unmarshal([]byte(raw), &persisted) != nil || persisted != cfg {
		t.Fatalf("failed save changed persisted config: %+v, error=%v", persisted, err)
	}
	if _, err := e.s.db.sql.Exec(fmt.Sprintf("PRAGMA max_page_count = %d", pages+64)); err != nil {
		t.Fatal(err)
	}
	if got, err := e.s.Apply(ctx, next); err != nil || got.Enabled || got.URL != "" {
		t.Fatalf("settings retry after freeing capacity: %+v, error=%v", got, err)
	}
}

type fullCertificateStore struct{ Secrets }

func (fullCertificateStore) Put(string, string) error { return syscall.ENOSPC }

func TestMCPHTTPSCertificateStorageFull(t *testing.T) {
	e := newEnv(t)
	e.s.sec = fullCertificateStore{e.sec}
	t.Cleanup(e.s.Close)
	if _, err := e.s.Apply(context.Background(), Config{Enabled: true, Scheme: schemeHTTPS}); err != nil {
		t.Fatal(err)
	}
	st := e.s.SetActive(true)
	if len(st.Listening) != 0 || !strings.Contains(st.BindError, "Free disk space") || !st.Enabled || st.Scheme != schemeHTTPS {
		t.Fatalf("expected actionable HTTPS failure without a fallback listener: %+v", st)
	}
}
