package api

import (
	"sync"

	tb "most/core/toolbroker"
)

// mcpHost is Core's trusted-host state for the MCP server (mcp-server.md).
type mcpHost struct {
	mu    sync.Mutex
	audit *tb.MemoryAudit
	// observers receive broker activity: the MCP server's client chats and Mux AI.
	observers []func(tb.Activity)
}

func (c *Core) mcpAuditSink() tb.AuditSink {
	c.mcp.mu.Lock()
	defer c.mcp.mu.Unlock()
	if c.mcp.audit == nil {
		c.mcp.audit = tb.NewMemoryAudit()
	}
	return c.mcp.audit
}

// AddBrokerObserver registers a trusted host observer of broker activity.
func (c *Core) AddBrokerObserver(f func(tb.Activity)) {
	c.mcp.mu.Lock()
	c.mcp.observers = append(c.mcp.observers, f)
	c.mcp.mu.Unlock()
}

func (c *Core) mcpObserve(a tb.Activity) {
	c.mcp.mu.Lock()
	obs := append([]func(tb.Activity){}, c.mcp.observers...)
	c.mcp.mu.Unlock()
	for _, f := range obs {
		f(a)
	}
}
