package store

import "context"

// AccountHistoryConversations pages already-known ordinary chats with a local message anchor.
func (s *Store) AccountHistoryConversations(ctx context.Context, account string, after int64) ([]*Conversation, error) {
	rows, err := s.queryer().QueryContext(ctx, conversationSelect+` WHERE c.account_id=? AND c.id>?
		AND c.kind IN ('dm','group','channel')
		AND NOT EXISTS (SELECT 1 FROM most_request_chat r WHERE r.conversation_id=c.id)
		AND EXISTS (SELECT 1 FROM most_item i WHERE i.conversation_id=c.id AND i.kind='message' AND i.relation_type='')
		ORDER BY c.id LIMIT 30`, account, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Conversation{}
	for rows.Next() {
		conv, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, conv)
	}
	return out, rows.Err()
}

func (s *Store) AccountHistoryConversation(ctx context.Context, account string, id int64) (*Conversation, error) {
	return scanConversation(s.queryer().QueryRowContext(ctx, conversationSelect+` WHERE c.account_id=? AND c.id=?
		AND c.kind IN ('dm','group','channel')
		AND NOT EXISTS (SELECT 1 FROM most_request_chat r WHERE r.conversation_id=c.id)
		AND EXISTS (SELECT 1 FROM most_item i WHERE i.conversation_id=c.id AND i.kind='message' AND i.relation_type='')`, account, id))
}
