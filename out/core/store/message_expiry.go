package store

import (
	"context"
	"database/sql"
	"errors"
)

type MessageExpiry struct {
	DurationMS       int64 `json:"duration_ms"`
	EffectiveSinceMS int64 `json:"effective_since_ms"`
}

func validMessageExpiry(ms int64) bool {
	switch ms {
	case 0, 3600000, 86400000, 604800000, 2592000000:
		return true
	default:
		return false
	}
}

func (s *Store) MessageExpiry(ctx context.Context, conv *Conversation) (MessageExpiry, error) {
	var policy MessageExpiry
	err := s.queryer().QueryRowContext(ctx, `SELECT duration_ms, effective_since_ms
		FROM most_message_expiry_policy WHERE account_id = ? AND conversation_native_id = ?`,
		conv.AccountID, conv.NativeID).Scan(&policy.DurationMS, &policy.EffectiveSinceMS)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return policy, err
}

// SetMessageExpiry rechecks the exact conversation and active profile in the write transaction.
// The duration only affects messages that have not already acquired a deadline.
func (s *Store) SetMessageExpiry(ctx context.Context, conv *Conversation, profile string, ms int64) (MessageExpiry, error) {
	if !validMessageExpiry(ms) {
		return MessageExpiry{}, errors.New("unsupported message expiry duration")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return MessageExpiry{}, err
	}
	defer tx.Rollback()
	var current bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM most_conversation WHERE id = ? AND account_id = ? AND native_id = ?
		AND kind IN ('dm', 'group') AND NOT EXISTS (SELECT 1 FROM most_request_chat WHERE conversation_id = ?))
		AND ? = COALESCE(NULLIF((SELECT value FROM most_pref WHERE scope = '' AND key = 'profile.active'), ''), ?)`,
		conv.ID, conv.AccountID, conv.NativeID, conv.ID, profile, GlobalProfile).Scan(&current); err != nil {
		return MessageExpiry{}, err
	}
	if !current {
		return MessageExpiry{}, errors.New("the chat or active profile changed")
	}

	var policy MessageExpiry
	if ms == 0 {
		_, err = tx.ExecContext(ctx, `DELETE FROM most_message_expiry_policy WHERE account_id = ? AND conversation_native_id = ?`,
			conv.AccountID, conv.NativeID)
	} else {
		err = tx.QueryRowContext(ctx, `INSERT INTO most_message_expiry_policy
			(account_id, conversation_native_id, duration_ms, effective_since_ms) VALUES (?, ?, ?, ?)
			ON CONFLICT (account_id, conversation_native_id) DO UPDATE SET duration_ms = excluded.duration_ms,
			effective_since_ms = CASE WHEN duration_ms = excluded.duration_ms THEN effective_since_ms ELSE excluded.effective_since_ms END
			RETURNING duration_ms, effective_since_ms`, conv.AccountID, conv.NativeID, ms, now()).
			Scan(&policy.DurationMS, &policy.EffectiveSinceMS)
	}
	if err != nil {
		return MessageExpiry{}, err
	}
	return policy, tx.Commit()
}

// NextMessageExpiry can sleep indefinitely when both the queue and active policy set are empty.
func (s *Store) NextMessageExpiry(ctx context.Context) (deadlineMS int64, enabled bool, err error) {
	err = s.queryer().QueryRowContext(ctx, `SELECT COALESCE((SELECT MIN(expires_ms) FROM most_message_expiry), 0),
		EXISTS (SELECT 1 FROM most_message_expiry_policy)`).Scan(&deadlineMS, &enabled)
	return
}

const messageExpiryBatch = 100

// ExpireDueMessages removes due items and their message relations in one bounded transaction.
// Search triggers and the Device Sync removal journal observe each deletion as part of the commit.
func (s *Store) ExpireDueMessages(ctx context.Context, atMS int64) (conversations []int64, more bool, err error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	type due struct{ id, conversation int64 }
	rows, err := tx.QueryContext(ctx, `SELECT e.item_id, i.conversation_id FROM most_message_expiry e
		JOIN most_item i ON i.id = e.item_id WHERE e.expires_ms <= ? ORDER BY e.expires_ms, e.item_id LIMIT ?`,
		atMS, messageExpiryBatch)
	if err != nil {
		return nil, false, err
	}
	var batch []due
	for rows.Next() {
		var item due
		if err = rows.Scan(&item.id, &item.conversation); err != nil {
			rows.Close()
			return nil, false, err
		}
		batch = append(batch, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, false, err
	}
	rows.Close()
	if len(batch) == 0 {
		return nil, false, nil
	}

	changed := make(map[int64]bool)
	for _, item := range batch {
		if err = expireMessage(ctx, tx, item.id); err != nil {
			return nil, false, err
		}
		if !changed[item.conversation] {
			changed[item.conversation] = true
			conversations = append(conversations, item.conversation)
		}
	}
	for _, id := range conversations {
		if _, err = tx.ExecContext(ctx, `UPDATE most_conversation SET
			last_activity_ts = COALESCE((SELECT MAX(ts) FROM most_item
				WHERE conversation_id = ?1 AND relation_type = '' AND kind NOT IN ('pending', 'story')), 0),
			unread_count = CASE WHEN `+unreadStartExists+` THEN unread_count ELSE MIN(unread_count,
				(SELECT COUNT(*) FROM most_item WHERE conversation_id = ?1
					AND from_me = 0 AND kind = 'message' AND relation_type = '')) END
			WHERE id = ?1`, id); err != nil {
			return nil, false, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, false, err
	}
	if s.mentions != nil {
		s.mentions.mu.Lock()
		for _, id := range conversations {
			delete(s.mentions.entries, id)
		}
		s.mentions.mu.Unlock()
	}
	return conversations, len(batch) == messageExpiryBatch, nil
}

const expiringMessageFamily = `WITH RECURSIVE family(id, account_id, conversation_id, native_id) AS (
	SELECT id, account_id, conversation_id, native_id FROM most_item WHERE id = ?1
	UNION
	SELECT child.id, child.account_id, child.conversation_id, child.native_id FROM most_item child
	JOIN family parent ON parent.native_id = child.relates_to
		AND parent.account_id = child.account_id AND parent.conversation_id = child.conversation_id
	WHERE child.relates_to <> '' AND child.relation_type IN ('edit', 'reaction', 'redaction', 'vote', 'poll_end')
) `

func expireMessage(ctx context.Context, tx *sql.Tx, id int64) error {
	for _, stmt := range []string{
		`INSERT OR IGNORE INTO most_expired_message (account_id, conversation_native_id, native_id)
		SELECT f.account_id, c.native_id, f.native_id FROM family f JOIN most_conversation c ON c.id = f.conversation_id`,
		`DELETE FROM most_item_text WHERE item_native_id IN (SELECT native_id FROM family)`,
		`DELETE FROM most_analyzer_ref WHERE item_id IN (SELECT id FROM family)`,
		`DELETE FROM most_item WHERE id IN (SELECT id FROM family)`,
	} {
		if _, err := tx.ExecContext(ctx, expiringMessageFamily+stmt, id); err != nil {
			return err
		}
	}
	return nil
}
