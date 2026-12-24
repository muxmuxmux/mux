package store

import "context"

// TelegramForumTopics reads the connector's saved canonical parent relations for one forum and
// account. The caller still checks that the room IDs belong to the forum and active profile.
func (s *Store) TelegramForumTopics(ctx context.Context, accountID, forumRoomID string) ([]*Conversation, error) {
	return s.liteConversations(ctx, `c.account_id = ? AND c.kind = 'group'
		AND NOT EXISTS (SELECT 1 FROM most_request_chat WHERE conversation_id = c.id)
		AND EXISTS (SELECT 1 FROM most_mx_state st
			WHERE st.room_id = c.native_id AND st.type = 'm.space.parent' AND st.state_key = ?
			AND CASE WHEN json_valid(st.content) THEN
				json_extract(st.content, '$.canonical') = 1 AND json_array_length(st.content, '$.via') > 0 END)
		ORDER BY c.title COLLATE NOCASE, c.id`, accountID, forumRoomID)
}
