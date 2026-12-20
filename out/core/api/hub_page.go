package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"most/core/store"
)

type hubPageParams struct {
	store.HubFilter
	Cursor string `json:"cursor"`
}

type hubPageCursor struct {
	Scope [32]byte              `json:"f"`
	Key   store.HubThreadCursor `json:"k"`
}

type hubThreadsPage struct {
	Threads    []*store.Thread `json:"threads"`
	NextCursor string          `json:"next_cursor,omitempty"`
}

func (c *Core) hubThreadsPage(ctx context.Context, raw json.RawMessage) (hubThreadsPage, error) {
	p, err := parse[hubPageParams](raw)
	if err != nil {
		return hubThreadsPage{}, err
	}
	f := p.HubFilter
	limit := f.Limit
	if limit < 1 || limit > 80 {
		return hubThreadsPage{}, errors.New("chat page size must be between 1 and 80")
	}
	f.Limit = 0
	filter, err := json.Marshal(f)
	if err != nil {
		return hubThreadsPage{}, err
	}
	digest := sha256.Sum256(filter)
	if p.Cursor != "" {
		var cursor hubPageCursor
		if len(p.Cursor) > 2048 {
			return hubThreadsPage{}, errors.New("invalid chat page cursor")
		}
		data, err := base64.RawURLEncoding.DecodeString(p.Cursor)
		if err != nil || json.Unmarshal(data, &cursor) != nil || cursor.Key.ID == "" || cursor.Scope != digest {
			return hubThreadsPage{}, errors.New("chat page cursor does not match this profile and filter")
		}
		f.PageAfter = &cursor.Key
	}
	f.Limit = limit + 1
	if err := c.fillHubMutes(&f); err != nil {
		return hubThreadsPage{}, err
	}
	f.Supplemental = c.mcpClientHubRows(ctx, f)
	start := time.Now()
	rows, err := c.reads.ListThreads(ctx, f)
	if err != nil {
		return hubThreadsPage{}, err
	}
	out := hubThreadsPage{Threads: rows}
	if len(rows) > limit {
		out.Threads = rows[:limit]
		cursor := hubPageCursor{Scope: digest, Key: rows[limit-1].HubCursor(len(f.Networks) == 0)}
		next, _ := json.Marshal(cursor)
		out.NextCursor = base64.RawURLEncoding.EncodeToString(next)
	}
	c.fillGitHubReasons(out.Threads)
	if p.Cursor == "" && f.IsHubList() {
		c.logFirstHub(start, len(out.Threads))
	}
	return out, nil
}
