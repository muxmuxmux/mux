package api

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// TestClosedPoolWaitsForItsLastConnection: closing a pool leaves a connection in use open. Core waits
// for it, for a bounded time, before the data folder is handed on.
func TestClosedPoolWaitsForItsLastConnection(t *testing.T) {
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	if waitPoolClosed(db, 20*time.Millisecond) {
		t.Fatal("a pool with a connection in use counted as closed")
	}
	go func() {
		time.Sleep(20 * time.Millisecond)
		_ = conn.Close()
	}()
	if !waitPoolClosed(db, 10*time.Second) {
		t.Fatal("the released connection was not noticed")
	}
}
