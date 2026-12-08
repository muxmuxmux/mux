package store

import (
	"context"
	"database/sql"
)

// ConversationsMissingAvatar pages through known group rooms that need an avatar.
func (s *Store) ConversationsMissingAvatar(ctx context.Context, account string, after int64, limit int) ([]*Conversation, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT c.id, c.native_id, c.kind
		FROM most_conversation c
		WHERE c.account_id = ? AND c.id > ? AND c.avatar = '' AND c.kind = 'group'
		ORDER BY c.id LIMIT ?`, account, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Conversation
	for rows.Next() {
		room := &Conversation{AccountID: account}
		if err := rows.Scan(&room.ID, &room.NativeID, &room.Kind); err != nil {
			return nil, err
		}
		out = append(out, room)
	}
	return out, rows.Err()
}

// ProjectConversationAvatar applies the observed room state and reports an actual change.
// When missingOnly is set, a background repair must also leave any saved picture intact.
func (s *Store) ProjectConversationAvatar(ctx context.Context, roomID int64, state *StateEvent, avatar string, missingOnly bool) (bool, error) {
	result, err := s.DB.ExecContext(ctx, `
		UPDATE most_conversation SET avatar = ?
		WHERE id = ? AND native_id = ? AND avatar <> ? AND (NOT ? OR avatar = '')
		AND EXISTS (SELECT 1 FROM most_mx_state WHERE room_id = ? AND type = 'm.room.avatar'
			AND state_key = '' AND ts = ? AND content = ?)`,
		avatar, roomID, state.RoomID, avatar, missingOnly, state.RoomID, state.TS, string(state.Content))
	return conversationAvatarChanged(result, err)
}

// SaveMissingConversationAvatar projects a cached portal image or an exact room read when no
// room avatar state exists. Explicit empty state represents a removal and wins over backfill.
func (s *Store) SaveMissingConversationAvatar(ctx context.Context, room *Conversation, avatar string) (bool, error) {
	result, err := s.DB.ExecContext(ctx, `
		UPDATE most_conversation SET avatar = ?
		WHERE id = ? AND account_id = ? AND native_id = ? AND avatar = '' AND kind = 'group'
		AND NOT EXISTS (SELECT 1 FROM most_mx_state WHERE room_id = ? AND type = 'm.room.avatar' AND state_key = '')`,
		avatar, room.ID, room.AccountID, room.NativeID, room.NativeID)
	return conversationAvatarChanged(result, err)
}

func conversationAvatarChanged(result sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count > 0, err
}
