package store

import (
	"bytes"
	"context"
	"encoding/json"
)

// OwnerMXID is the user's own Matrix ID inside localmx. Connectors name it in an event's
// m.mentions when someone mentions the user or replies to the user's message (chat-networks.md
// "Mentions").
const OwnerMXID = "@owner:most.local"

// MentionsOwner reports whether an event's content names the user in m.mentions.user_ids. A room
// mention (@room, @channel, @everyone) does not count.
func MentionsOwner(content []byte) bool {
	if !bytes.Contains(content, []byte(OwnerMXID)) {
		return false
	}
	var c struct {
		Mentions *struct {
			UserIDs []string `json:"user_ids"`
		} `json:"m.mentions"`
	}
	if json.Unmarshal(content, &c) != nil || c.Mentions == nil {
		return false
	}
	for _, u := range c.Mentions.UserIDs {
		if u == OwnerMXID {
			return true
		}
	}
	return false
}

// itemMentionsOwner is whether a stored item is an incoming message that mentions the user.
func itemMentionsOwner(it *Item) bool {
	return !it.FromMe && it.RelationType == "" && it.Kind == "message" && MentionsOwner(it.Payload)
}

// maxMentionScan bounds how many unread messages of one conversation are checked for a mention.
const maxMentionScan = 500

// UnreadMentions returns the conversations whose unread incoming messages (their newest
// unread_count messages from others) include one that mentions the user (views.md "Hub list").
func (s *Store) UnreadMentions(ctx context.Context) (map[int64]bool, error) {
	rows, err := s.queryer().QueryContext(ctx, `
		SELECT c.id, c.unread_count FROM most_conversation c WHERE c.unread_count > 0`)
	if err != nil {
		return nil, err
	}
	type cand struct {
		id     int64
		unread int
	}
	var cands []cand
	for rows.Next() {
		var c cand
		if err := rows.Scan(&c.id, &c.unread); err != nil {
			rows.Close()
			return nil, err
		}
		cands = append(cands, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[int64]bool{}
	for _, c := range cands {
		// Messages are listed newest first; the newest unread_count of them are the unread ones.
		rs, err := s.queryer().QueryContext(ctx, `SELECT u.payload FROM (SELECT it.payload FROM most_item it
			WHERE it.conversation_id = ? AND it.from_me = 0 AND it.relation_type = '' AND it.kind = 'message'
			ORDER BY it.ts DESC, it.id DESC LIMIT ?) u WHERE instr(u.payload, ?) > 0`, c.id, min(c.unread, maxMentionScan), OwnerMXID)
		if err != nil {
			return nil, err
		}
		for rs.Next() {
			var payload []byte
			if err := rs.Scan(&payload); err != nil {
				rs.Close()
				return nil, err
			}
			if MentionsOwner(payload) {
				out[c.id] = true
				break
			}
		}
		rs.Close()
		if err := rs.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}
