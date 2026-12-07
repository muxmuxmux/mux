package mcpserver

import (
	"errors"
	"syscall"

	"github.com/mattn/go-sqlite3"
)

// IsStorageFull identifies capacity errors without treating other I/O or SQLite failures as full.
func IsStorageFull(err error) bool {
	var sqliteErr sqlite3.Error
	return errors.Is(err, syscall.ENOSPC) ||
		(errors.As(err, &sqliteErr) && (sqliteErr.Code == sqlite3.ErrFull || errors.Is(sqliteErr.SystemErrno, syscall.ENOSPC)))
}

const storageWriteNotice = "MCP could not save some state because disk storage is full. Free disk space and reopen Mux to clear this notice."

// recordStorageFailure reports the first capacity failure in this run. Optional history writes
// can fail while the saved grants and underlying data remain readable.
func (s *Server) recordStorageFailure(err error) {
	if IsStorageFull(err) && s.storageFull.CompareAndSwap(false, true) {
		s.opts.Logf("mcp: disk storage is full")
		s.opts.Emit("mcp.status", nil)
	}
}
