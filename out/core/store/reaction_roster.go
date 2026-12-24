package store

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
)

// ReactionPerson carries the saved display identity of one confirmed reactor.
type ReactionPerson struct {
	Name   string `json:"name"`
	Avatar string `json:"avatar,omitempty"`
	FromMe bool   `json:"from_me,omitempty"`
}

type ReactionRoster struct {
	Key              string           `json:"key"`
	Count            int              `json:"count"`
	Shortcode        string           `json:"shortcode,omitempty"`
	People           []ReactionPerson `json:"people"`
	NamesUnavailable bool             `json:"names_unavailable,omitempty"`
}

type rosterBucket struct {
	ReactionRoster
	peopleSeen map[int64]bool
	ownItems   map[int64]bool
}

func (b *rosterBucket) addOwn(itemID int64) bool {
	if b.ownItems[itemID] {
		return false
	}
	b.ownItems[itemID] = true
	if !b.peopleSeen[0] {
		b.People = append(b.People, ReactionPerson{Name: "You", FromMe: true})
		b.peopleSeen[0] = true
	}
	return true
}

// MessageReactions reads one conversation's confirmed reactions on demand. Sender details
// are resolved only for the exact confirmed relation rows and do not inflate timeline items.
func (s *Store) MessageReactions(ctx context.Context, conv *Conversation, itemIDs []int64) ([]ReactionRoster, error) {
	out := []ReactionRoster{}
	if len(itemIDs) == 0 {
		return out, nil
	}
	args := []any{conv.Network, conv.ID, conv.AccountID}
	for _, itemID := range itemIDs {
		args = append(args, itemID)
	}
	// The unary pluses leave only the relation index to find a message's reactions and removals,
	// so neither reads every item of the conversation or of the account.
	rows, err := s.queryer().QueryContext(ctx, `SELECT target.id,
		CASE WHEN target.kind = 'github' THEN CAST(target.payload AS TEXT) ELSE '' END,
		COALESCE(r.summary, ''), COALESCE(r.from_me, 0), COALESCE(actor.id, 0),
		COALESCE(actor.display_name, ''), COALESCE(actor.avatar, ''),
		CASE WHEN r.summary LIKE 'mxc://%' THEN CAST(r.payload AS TEXT) ELSE '' END
	FROM most_item target
	LEFT JOIN most_item r ON target.kind = 'message' AND r.relates_to <> '' AND r.relates_to = target.native_id
		AND +r.conversation_id = target.conversation_id AND +r.account_id = target.account_id
		AND r.relation_type = 'reaction' AND r.send_status IN ('', 'sent', 'delivered', 'read')
		AND NOT EXISTS (SELECT 1 FROM most_item removed WHERE removed.relates_to <> ''
			AND removed.relates_to = r.native_id AND removed.relation_type = 'redaction'
			AND +removed.conversation_id = r.conversation_id AND +removed.account_id = r.account_id
			AND removed.send_status IN ('', 'sent', 'delivered', 'read'))
	LEFT JOIN most_identity actor ON actor.id = r.sender_identity_id AND actor.network = ?
	WHERE target.conversation_id = ? AND target.account_id = ? AND target.relation_type = ''
		AND target.kind IN ('message', 'github') AND target.id IN (`+placeholders(len(itemIDs))+`)
		AND NOT EXISTS (SELECT 1 FROM most_item removed WHERE removed.relates_to <> ''
			AND removed.relates_to = target.native_id AND removed.relation_type = 'redaction'
			AND +removed.conversation_id = target.conversation_id AND +removed.account_id = target.account_id
			AND removed.send_status IN ('', 'sent', 'delivered', 'read'))
	ORDER BY target.id, r.ts, r.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	buckets := make(map[string]*rosterBucket)
	bucket := func(key string) *rosterBucket {
		b := buckets[key]
		if b == nil {
			b = &rosterBucket{
				ReactionRoster: ReactionRoster{Key: key, People: []ReactionPerson{}},
				peopleSeen:     make(map[int64]bool),
				ownItems:       make(map[int64]bool),
			}
			buckets[key] = b
		}
		return b
	}
	for rows.Next() {
		var itemID, actorID int64
		var fromMe bool
		var rollup, key, name, avatar, content string
		if err = rows.Scan(&itemID, &rollup, &key, &fromMe, &actorID, &name, &avatar, &content); err != nil {
			return nil, err
		}
		if rollup != "" {
			// GitHub has only its provider totals and explicit viewer reaction flags.
			var github struct {
				Counts map[string]int    `json:"reactions"`
				Mine   map[string]string `json:"my_reactions"`
			}
			if json.Unmarshal([]byte(rollup), &github) == nil {
				for key, count := range github.Counts {
					if count <= 0 {
						continue
					}
					b := bucket(key)
					b.Count += count
					_, own := github.Mine[key]
					if own {
						b.addOwn(itemID)
					}
					b.NamesUnavailable = b.NamesUnavailable || !own || count > 1
				}
			}
			continue
		}
		if key == "" {
			continue
		}
		b := bucket(key)
		if b.Shortcode == "" && content != "" {
			b.Shortcode = reactionShortcode(content)
		}
		if fromMe {
			if b.addOwn(itemID) {
				b.Count++
			}
			continue
		}
		b.Count++
		if actorID == 0 || strings.TrimSpace(name) == "" {
			b.NamesUnavailable = true
		} else if !b.peopleSeen[actorID] {
			b.peopleSeen[actorID] = true
			b.People = append(b.People, ReactionPerson{Name: name, Avatar: avatar})
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for _, b := range buckets {
		out = append(out, b.ReactionRoster)
	}
	slices.SortFunc(out, func(a, b ReactionRoster) int { return strings.Compare(a.Key, b.Key) })
	return out, nil
}
