package store

import (
	"context"
	"strings"
)

// TimelineQuery narrows and pages a person timeline, All activity or a merged group's timeline
// (views.md "Network filter and search"). Empty fields do not filter.
type TimelineQuery struct {
	// BeforeTS ends the page before this time (0 = now); the page is the newest items before it.
	BeforeTS int64 `json:"before_ts,omitempty"`
	// AfterTS, when set, starts the page at this time instead: the oldest items at or after it.
	AfterTS int64 `json:"after_ts,omitempty"`
	Limit   int   `json:"limit,omitempty"`
	// Networks and AccountIDs keep only items of those networks or accounts.
	Networks   []string `json:"networks,omitempty"`
	AccountIDs []string `json:"account_ids,omitempty"`
	// Query keeps only items matching a full-text search.
	Query string `json:"query,omitempty"`
}

// ftsMatch turns typed words into an FTS MATCH expression of prefix terms, or "" for none.
func (s *Store) ftsMatch(query string) string {
	terms := strings.Fields(query)
	for i, t := range terms {
		t = strings.ReplaceAll(t, `"`, `""`)
		if s.fts5 {
			terms[i] = `"` + t + `"*`
		} else {
			terms[i] = `"` + t + `*"`
		}
	}
	return strings.Join(terms, " ")
}

// timelineItems runs one timeline page: timeline items (no relations) of the conversations or items
// that scope selects, narrowed by q, returned oldest first with their relations folded in.
func (s *Store) timelineItems(ctx context.Context, scope string, scopeArgs []any, q TimelineQuery) ([]*Item, error) {
	if q.Limit <= 0 {
		q.Limit = 50
	}
	where := []string{`it.relation_type = ''`, `(` + scope + `)`}
	args := append([]any(nil), scopeArgs...)
	// Calendar events show only once they have surfaced (calendar-meetings.md "Surfacing").
	where = append(where, EventSurfacedSQL)
	args = append(args, now())
	if len(q.Networks) > 0 {
		where = append(where, `it.account_id IN (SELECT id FROM most_account WHERE network IN (`+placeholders(len(q.Networks))+`))`)
		for _, n := range q.Networks {
			args = append(args, n)
		}
	}
	if len(q.AccountIDs) > 0 {
		where = append(where, `it.account_id IN (`+placeholders(len(q.AccountIDs))+`)`)
		for _, a := range q.AccountIDs {
			args = append(args, a)
		}
	}
	if m := s.ftsMatch(q.Query); m != "" {
		where = append(where, `it.id IN (SELECT ref FROM most_fts WHERE most_fts MATCH ? AND kind IN ('item', 'transcript'))`)
		args = append(args, m)
	}
	order := `ORDER BY it.ts DESC, it.id DESC`
	if q.AfterTS > 0 {
		where = append(where, `it.ts >= ?`)
		args = append(args, q.AfterTS)
		order = `ORDER BY it.ts ASC, it.id ASC`
	} else {
		before := q.BeforeTS
		if before <= 0 {
			before = 1<<62 - 1
		}
		where = append(where, `it.ts < ?`)
		args = append(args, before)
	}
	args = append(args, q.Limit)
	rows, err := s.DB.QueryContext(ctx, `SELECT `+itemCols+itemFrom+` WHERE `+strings.Join(where, ` AND `)+` `+order+` LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	var items []*Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, it)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if q.AfterTS <= 0 {
		for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
			items[i], items[j] = items[j], items[i]
		}
	}
	if len(items) > 0 {
		if err = s.foldRelations(ctx, items); err != nil {
			return nil, err
		}
	}
	return items, nil
}
