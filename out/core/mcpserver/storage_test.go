package mcpserver

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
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

// fullDiskDriver opens databases that cannot grow.
func fullDiskDriver() string {
	startupFixtureOnce.Do(func() {
		sql.Register(startupFixtureDriver, &sqlite3.SQLiteDriver{ConnectHook: func(c *sqlite3.SQLiteConn) error {
			_, err := c.Exec("PRAGMA max_page_count = 1", nil)
			return err
		}})
	})
	return startupFixtureDriver
}

func TestMCPStorageFullAtStartup(t *testing.T) {
	db, err := OpenDB(context.Background(), fullDiskDriver(), ":memory:")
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

// Every append prunes, so neither prune may read each stored row.
func TestPruningUsesIndexes(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "mcp.db")
	open := func(driver string) *DB {
		t.Helper()
		db, err := OpenDB(ctx, driver, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db
	}
	plan := func(db *DB, query string, args ...any) string {
		t.Helper()
		rows, err := db.sql.QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out strings.Builder
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			out.WriteString(detail + "\n")
		}
		return out.String()
	}
	check := func(db *DB) {
		t.Helper()
		if p := plan(db, pruneAuditSQL, 1); strings.Contains(p, "SCAN mcp_audit") {
			t.Fatalf("audit prune scans the table:\n%s", p)
		}
		if p := plan(db, pruneActivitySQL, "c", "c", 1); strings.Contains(p, "SEARCH mcp_activity USING INDEX") {
			t.Fatalf("activity prune reads the entries:\n%s", p)
		}
	}
	db := open("sqlite3-fk-wal")
	check(db)

	// A database from before the indexes gains them on open, and opens without them on a full disk.
	for _, q := range []string{`DROP INDEX mcp_activity_size`, `DROP INDEX mcp_audit_ts`, `VACUUM`} {
		if _, err := db.sql.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	full := open(fullDiskDriver())
	var indexes int
	if err := full.sql.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name IN ('mcp_activity_size', 'mcp_audit_ts')`).Scan(&indexes); err != nil || indexes != 0 {
		t.Fatalf("indexes on a full disk = %d, %v", indexes, err)
	}
	if err := full.Close(); err != nil {
		t.Fatal(err)
	}
	check(open("sqlite3-fk-wal"))
}

func TestAuditPruneKeepsRecentEntries(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	now := time.Now()
	for _, age := range []time.Duration{40 * 24 * time.Hour, 29 * 24 * time.Hour, 0} {
		if err := e.s.db.appendAudit(ctx, tb.AuditEntry{Time: now.Add(-age), Event: tb.AuditCall}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := e.s.db.loadAudit(ctx)
	if err != nil || len(got) != 2 {
		t.Fatalf("audit = %+v, %v", got, err)
	}
	if _, err := e.s.db.sql.Exec(`INSERT INTO mcp_audit (id, ts, entry_json) VALUES (10001, ?, '{}')`, now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := e.s.db.appendAudit(ctx, tb.AuditEntry{Time: now, Event: tb.AuditCall}); err != nil {
		t.Fatal(err)
	}
	var oldest, n int
	if err := e.s.db.sql.QueryRow(`SELECT MIN(id), COUNT(*) FROM mcp_audit`).Scan(&oldest, &n); err != nil || oldest != 3 || n != 3 {
		t.Fatalf("after the 10,000 cap: oldest %d of %d, %v", oldest, n, err)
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
