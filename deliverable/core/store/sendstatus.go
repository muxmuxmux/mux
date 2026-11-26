package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/mattn/go-sqlite3"
)

// SetItemSendStatus records the connector's reported state. SQLite contention is retried here,
// independently of the transport send. Returns zero when nothing changed.
func (s *Store) SetItemSendStatus(ctx context.Context, nativeID, status, errMsg string) (int64, error) {
	id, err := s.writeSendStatus(ctx, nativeID, status, errMsg, false)
	for _, wait := range []time.Duration{100 * time.Millisecond, 500 * time.Millisecond, 2 * time.Second} {
		var sqliteErr sqlite3.Error
		if !errors.As(err, &sqliteErr) || (sqliteErr.Code != sqlite3.ErrBusy && sqliteErr.Code != sqlite3.ErrLocked) {
			break
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return 0, ctx.Err()
		case <-timer.C:
		}
		id, err = s.writeSendStatus(ctx, nativeID, status, errMsg, true)
	}
	return id, err
}

func (s *Store) writeSendStatus(ctx context.Context, nativeID, status, errMsg string, retry bool) (int64, error) {
	var convID int64
	// Sent, delivered and read progress in order. A retry must also leave in place a success that
	// another callback could have saved during the wait.
	err := s.DB.QueryRowContext(ctx, `UPDATE most_item SET send_status = ?1, send_error = ?2 WHERE native_id = ?3
		AND NOT (?1 <> 'failed' AND `+statusRank("send_status")+` > `+statusRank("?1")+`)
		AND NOT (?1 = 'uncertain' AND send_status = 'failed')
		AND NOT (?1 = 'failed' AND send_status IN ('sent', 'delivered', 'read') AND
			(?4 OR EXISTS (SELECT 1 FROM most_blast_attempt WHERE item_native_id = most_item.native_id)))
		RETURNING conversation_id`, status, errMsg, nativeID, retry).Scan(&convID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return convID, err
}
