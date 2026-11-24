package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/rs/zerolog"
)

// logTailBytes bounds how much of the log a Logs screen request reads.
const logTailBytes = 4 << 20

// LogEntry is one line of the core log, for the Logs screen (login-and-health.md).
type LogEntry struct {
	Time    string          `json:"time"`
	Level   string          `json:"level"`
	Network string          `json:"network,omitempty"`
	Message string          `json:"message"`
	Error   string          `json:"error,omitempty"`
	Raw     json.RawMessage `json:"raw"`
}

type logsQuery struct {
	// Network keeps one bridge's entries; "core" keeps entries no bridge wrote; empty keeps all.
	Network  string `json:"network"`
	MinLevel string `json:"min_level"`
	Limit    int    `json:"limit"`
}

func (c *Core) logPath() string { return filepath.Join(c.cfg.DataDir, "logs", "most.log") }

// logsTail returns the newest matching entries, oldest first.
func (c *Core) logsTail(q logsQuery) ([]LogEntry, error) {
	if q.Limit <= 0 || q.Limit > 2000 {
		q.Limit = 500
	}
	minLevel := zerolog.TraceLevel
	if q.MinLevel != "" {
		if l, err := zerolog.ParseLevel(q.MinLevel); err == nil {
			minLevel = l
		}
	}
	data, err := readTail(c.logPath(), logTailBytes)
	if err != nil {
		return nil, err
	}
	entries := make([]LogEntry, 0, q.Limit)
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Bytes()
		var f struct {
			Time    string `json:"time"`
			Level   string `json:"level"`
			Network string `json:"network"`
			Message string `json:"message"`
			Error   string `json:"error"`
		}
		if json.Unmarshal(line, &f) != nil {
			continue // the first line of a tail read is usually cut
		}
		if q.Network == "core" && f.Network != "" || q.Network != "" && q.Network != "core" && f.Network != q.Network {
			continue
		}
		if l, err := zerolog.ParseLevel(f.Level); err == nil && l < minLevel {
			continue
		}
		entries = append(entries, LogEntry{Time: f.Time, Level: f.Level, Network: f.Network,
			Message: f.Message, Error: f.Error, Raw: json.RawMessage(bytes.Clone(line))})
	}
	if len(entries) > q.Limit {
		entries = entries[len(entries)-q.Limit:]
	}
	return entries, nil
}

// readTail reads the last n bytes of the log, reaching into the rotated file when the current one is short.
func readTail(path string, n int64) ([]byte, error) {
	cur, err := tailOf(path, n)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if rest := n - int64(len(cur)); rest > 0 {
		if prev, err := tailOf(path+".1", rest); err == nil {
			return append(prev, cur...), nil
		}
	}
	return cur, nil
}

func tailOf(path string, n int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	off := fi.Size() - n
	if off < 0 {
		off = 0
	}
	if _, err = f.Seek(off, io.SeekStart); err != nil {
		return nil, err
	}
	return io.ReadAll(f)
}

// setDebugLogging raises or restores the log detail for the core and every bridge until restart.
func (c *Core) setDebugLogging(on bool) {
	if on {
		c.logLevel.Store(int32(zerolog.DebugLevel))
	} else {
		c.logLevel.Store(int32(c.baseLevel))
	}
	c.log.Info().Bool("debug", on).Msg("Log detail changed")
}

func (c *Core) debugLogging() bool { return zerolog.Level(c.logLevel.Load()) <= zerolog.DebugLevel }

// levelWriter drops lines below a level that can change at runtime. Error lines a network declares
// benign (networks.Network.BenignErrors) are written at debug level instead.
type levelWriter struct {
	w      io.Writer
	min    *atomic.Int32
	benign [][]string
}

func (lw *levelWriter) Write(p []byte) (int, error) { return lw.w.Write(p) }

func (lw *levelWriter) WriteLevel(l zerolog.Level, p []byte) (int, error) {
	if l == zerolog.ErrorLevel && lw.isBenign(p) {
		l = zerolog.DebugLevel
		p = bytes.Replace(p, []byte(`"level":"error"`), []byte(`"level":"debug"`), 1)
	}
	if l < zerolog.Level(lw.min.Load()) {
		return len(p), nil
	}
	return lw.w.Write(p)
}

func (lw *levelWriter) isBenign(p []byte) bool {
	for _, texts := range lw.benign {
		all := true
		for _, t := range texts {
			if !bytes.Contains(p, []byte(t)) {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
}

// closedSafeFile drops writes once the log file is closed, so a late line from a connector's
// goroutine after Shutdown is not an error.
type closedSafeFile struct {
	mu     sync.RWMutex
	f      *os.File
	closed bool
}

func (c *closedSafeFile) Write(p []byte) (int, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.closed {
		return len(p), nil
	}
	return c.f.Write(p)
}

func (c *closedSafeFile) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return c.f.Close()
}
