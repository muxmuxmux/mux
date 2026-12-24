package store

import (
	"context"
	"database/sql"
	"errors"
)

const muxChatNetwork = "muxchat"

type muxChatReceipt struct {
	key  string
	hash string
}

type muxChatReceiptKey struct{}

// InsertMuxChatIncoming commits the message together with its delivery receipt. Deleting the
// visible item locally does not reopen the delivery ID to a retry.
func (s *Store) InsertMuxChatIncoming(ctx context.Context, it *Item, id, hash string) (bool, error) {
	if it.FromMe || it.Kind != "message" || it.RelationType != "" {
		return false, errors.New("not an incoming Mux message")
	}
	ctx = context.WithValue(ctx, muxChatReceiptKey{}, muxChatReceipt{key: "received:" + id, hash: hash})
	return s.InsertItem(ctx, it, true)
}

func recordMuxChatReceipt(ctx context.Context, tx *sql.Tx, item *Item) (bool, error) {
	receipt, ok := ctx.Value(muxChatReceiptKey{}).(muxChatReceipt)
	if !ok {
		return true, nil
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO most_source_state (account_id, key, value)
		SELECT id, ?, ? FROM most_account WHERE id = ? AND network = ?
		ON CONFLICT (account_id, key) DO NOTHING`, receipt.key, receipt.hash, item.AccountID, muxChatNetwork)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n != 0 {
		return n != 0, err
	}
	var existing string
	err = tx.QueryRowContext(ctx, `SELECT value FROM most_source_state WHERE account_id = ? AND key = ?`,
		item.AccountID, receipt.key).Scan(&existing)
	if err == nil && existing != receipt.hash {
		err = errors.New("Mux message ID was already used")
	}
	return false, err
}

// MuxChatReceived admits a repeat receipt without rewriting its previously saved attachment.
func (s *Store) MuxChatReceived(ctx context.Context, accountID, id, hash string) (bool, error) {
	existing, err := s.SourceState(ctx, accountID, "received:"+id)
	if err != nil || existing == "" {
		return false, err
	}
	if existing != hash {
		return false, errors.New("Mux message ID was already used")
	}
	return true, nil
}

const muxChatPending = ` WHERE it.account_id = ? AND it.from_me = 1 AND it.kind = 'message' AND it.relation_type = ''
		AND it.send_status = 'pending' AND EXISTS (
			SELECT 1 FROM most_conversation c WHERE c.id = it.conversation_id
			AND c.account_id = it.account_id AND c.native_id = ?
			AND NOT EXISTS (SELECT 1 FROM most_request_chat r WHERE r.conversation_id = c.id))`

// NextMuxChatSend reads only a pending item explicitly queued for this exact peer and chat.
func (s *Store) NextMuxChatSend(ctx context.Context, accountID, nativeChatID string) (*Item, error) {
	item, err := scanItem(s.queryer().QueryRowContext(ctx, `SELECT `+itemCols+itemFrom+muxChatPending+
		` ORDER BY it.id LIMIT 1`, accountID, nativeChatID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

// CountMuxChatPending includes durable queued messages regardless of whether the peer is online.
func (s *Store) CountMuxChatPending(ctx context.Context, accountID, nativeChatID string) (int, error) {
	var count int
	err := s.queryer().QueryRowContext(ctx, `SELECT count(*) FROM most_item it`+muxChatPending,
		accountID, nativeChatID).Scan(&count)
	return count, err
}
