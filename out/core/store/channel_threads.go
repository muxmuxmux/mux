package store

import (
	"bytes"
	"context"
	"encoding/json"
)

// The index and both thread reads use the same guarded expression. Older items already carry
// this relation in their original payload; opening a thread does not need to rewrite them.
const channelThreadRootSQL = `(CASE WHEN json_valid(payload) THEN
	CASE WHEN json_extract(payload, '$."m.relates_to".rel_type') = 'm.thread'
		AND json_type(payload, '$."m.relates_to".event_id') = 'text'
		THEN NULLIF(json_extract(payload, '$."m.relates_to".event_id'), '') END END)`

const channelThreadItemSQL = `kind = 'message' AND relation_type = ''
	AND event_type IN ('m.room.message', 'm.sticker') AND ` + channelThreadRootSQL + ` IS NOT NULL`

func channelThreadRoot(it *Item) string {
	if it.Kind != "message" || it.RelationType != "" || (it.EventType != "m.room.message" && it.EventType != "m.sticker") ||
		!bytes.Contains(it.Payload, []byte("m.thread")) {
		return ""
	}
	var payload struct {
		Relation struct {
			Type string `json:"rel_type"`
			Root string `json:"event_id"`
		} `json:"m.relates_to"`
	}
	if json.Unmarshal(it.Payload, &payload) != nil || payload.Relation.Type != "m.thread" || payload.Relation.Root == it.NativeID {
		return ""
	}
	return payload.Relation.Root
}

// ChannelThreadPage returns only children of the exact provider root in the original account's
// conversation. Parent rendering and profile access are handled separately by the caller.
func (s *Store) ChannelThreadPage(ctx context.Context, conv *Conversation, root string, beforeTS, beforeID int64, limit int) ([]*Item, error) {
	return s.timelineItems(ctx,
		`it.conversation_id = ? AND it.account_id = ? AND it.native_id <> ?
			AND `+channelThreadItemSQL+` AND `+channelThreadRootSQL+` = ?`,
		[]any{conv.ID, conv.AccountID, root, root}, TimelineQuery{
			BeforeTS: beforeTS, BeforeID: beforeID, Limit: limit, skipCalendarActivity: true,
		})
}

// ChannelThreadCounts batches reply counts for parent items on the current screen. IDs from
// another conversation/account cannot make it inspect another thread.
func (s *Store) ChannelThreadCounts(ctx context.Context, conv *Conversation, itemIDs []int64) (map[string]int, error) {
	counts := make(map[string]int)
	if len(itemIDs) == 0 {
		return counts, nil
	}
	args := []any{conv.ID, conv.AccountID}
	for _, itemID := range itemIDs {
		args = append(args, itemID)
	}
	rows, err := s.queryer().QueryContext(ctx, `SELECT root.native_id,
		(SELECT COUNT(*) FROM most_item
			WHERE conversation_id = root.conversation_id AND account_id = root.account_id
				AND native_id <> root.native_id AND `+channelThreadItemSQL+`
				AND `+channelThreadRootSQL+` = root.native_id)
		FROM most_item root WHERE root.conversation_id = ? AND root.account_id = ?
			AND root.kind = 'message' AND root.relation_type = '' AND root.id IN (`+placeholders(len(itemIDs))+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var root string
		var count int
		if err = rows.Scan(&root, &count); err != nil {
			return nil, err
		}
		if count > 0 {
			counts[root] = count
		}
	}
	return counts, rows.Err()
}
