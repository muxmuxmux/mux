package graph

import (
	"context"
	"math"
	"sort"
)

// The user on the Graph page (graph.md "Show me" and "Links to the user"): every self person as
// one node, linked to the people the user has a direct relationship with. These links are kept
// apart from the edges, so circles, bridges, Connections and strengths never see them.

const (
	// maxChatWeight caps a chat link: log₂(1 + n) ÷ 2 reaches it at 255 messages.
	maxChatWeight = 4
	maxCallWeight = 3
)

// chatWeight is a chat link's weight for n messages and emails: log₂(1 + n) ÷ 2, at most 4.
func chatWeight(n int) float64 {
	return math.Min(maxChatWeight, math.Log2(1+float64(n))/2)
}

// loadMe finds the self persons: the user is the lowest-numbered, with the first picture any of
// them has.
func (g *Graph) loadMe(ctx context.Context, n *network) error {
	rows, err := g.main.QueryContext(ctx, `SELECT id FROM most_person WHERE is_self = 1 ORDER BY id`)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err = rows.Err(); err != nil || len(ids) == 0 {
		return err
	}
	ps, err := g.loadPeople(ctx, ids, nil)
	if err != nil {
		return err
	}
	for _, id := range ids {
		n.isSelf[id] = true
		p := ps.byID[id]
		if p == nil {
			// A self person with no identity left: its ID still stands for the user.
			p = &Person{ID: id, self: true}
		}
		if n.me == nil {
			me := *p
			n.me = &me
		}
		if n.me.Avatar == "" && p.Avatar != "" {
			n.me.Avatar = p.Avatar
		}
		if n.me.Name == "" && p.Name != "" {
			n.me.Name = p.Name
		}
	}
	return nil
}

// linkMeThreads adds chat and call links from the user's own thread with each person.
func (g *Graph) linkMeThreads(ctx context.Context, n *network, since int64) error {
	if n.me == nil {
		return nil
	}
	rows, err := g.main.QueryContext(ctx, `SELECT c.thread_person_id, it.kind = 'call', COUNT(*)
		FROM most_conversation c JOIN most_item it ON it.conversation_id = c.id
		WHERE c.thread_kind = 'person' AND c.thread_person_id IS NOT NULL
			AND it.relation_type = '' AND it.kind IN ('message', 'email', 'call') AND it.ts >= ?
		GROUP BY 1, 2 ORDER BY 1, 2`, since)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var pid int64
		var call bool
		var count int
		if err = rows.Scan(&pid, &call, &count); err != nil {
			return err
		}
		kind, w, max := EdgeChat, chatWeight(count), float64(maxChatWeight)
		if call {
			kind, w, max = EdgeCall, math.Min(maxCallWeight, float64(count)), maxCallWeight
		}
		n.linkMe(pid, kind, w, max, "")
		if e := n.meEdges[pid]; e != nil && e.kinds[kind] != nil {
			e.kinds[kind].Count = count
		}
	}
	return rows.Err()
}

// NetworkMe is the user on the Graph page, for Show me: the self person to draw and their links
// to the people in the result (A is the user).
type NetworkMe struct {
	Person Person        `json:"person"`
	Links  []NetworkLink `json:"links"`
}

// networkMe is the user and their links to the people [in], by person ID.
func networkMe(n *network, in map[int64]bool) *NetworkMe {
	if n.me == nil {
		return nil
	}
	out := &NetworkMe{Person: *n.me, Links: []NetworkLink{}}
	for other, e := range n.meEdges {
		if in[other] {
			out.Links = append(out.Links, NetworkLink{A: n.me.ID, B: other, Weight: math.Round(e.weight*10) / 10})
		}
	}
	sort.Slice(out.Links, func(i, j int) bool { return out.Links[i].B < out.Links[j].B })
	return out
}
