package store

import (
	"context"
	"database/sql"
	"errors"
)

func liveSMSChange(change DeviceSyncChange) bool {
	return !change.Removed && !change.FromMe && change.Sequence > 0 &&
		(change.Network == "androidsms" || change.Network == "gmessages") && validDeviceSyncChange(change)
}

// DeviceSyncExportLiveSMS reads the ordinary source projection for one committed incoming text.
// This creates a journal sequence if the first pull has yet to initialize the stream.
func (s *Store) DeviceSyncExportLiveSMS(ctx context.Context, itemID int64) (string, DeviceSyncChange, error) {
	var generation string
	var change DeviceSyncChange
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", change, err
	}
	defer tx.Rollback()
	var key deviceSyncKey
	if err := tx.QueryRowContext(ctx, `SELECT i.account_id,c.native_id,i.native_id
		FROM most_item i JOIN most_conversation c ON c.id=i.conversation_id AND c.account_id=i.account_id
		JOIN most_account a ON a.id=i.account_id WHERE i.id=? AND i.from_me=0 AND i.relation_type=''
		AND (a.network='gmessages' AND a.kind='chat' AND a.id NOT LIKE 'device-sync:%' OR (`+
		deviceSyncNativeSMSAccount+`))`, itemID).Scan(&key.account, &key.chat, &key.item); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
		return "", change, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO most_device_sync_stream(id,generation,snapshot_through)
		VALUES (1,lower(hex(randomblob(16))),(SELECT coalesce(max(id),0) FROM most_item))`); err != nil {
		return "", change, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT generation FROM most_device_sync_stream WHERE id=1`).Scan(&generation); err != nil {
		return "", change, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT sequence FROM most_device_sync_journal
		WHERE account_id=? AND conversation_native=? AND item_native=?`, key.account, key.chat, key.item).Scan(&key.seq); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return "", change, err
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO most_device_sync_journal(account_id,conversation_native,item_native)
			VALUES (?,?,?)`, key.account, key.chat, key.item)
		if err != nil {
			return "", change, err
		}
		key.seq, err = result.LastInsertId()
		if err != nil {
			return "", change, err
		}
	}
	snapshot := &Store{readTx: tx}
	members, err := snapshot.LoadMembership(ctx)
	if err == nil {
		change, err = readDeviceSyncChange(ctx, tx, snapshot, members, generation, key)
	}
	if err != nil || !liveSMSChange(change) {
		return "", DeviceSyncChange{}, err
	}
	return generation, change, tx.Commit()
}

type DeviceSyncLiveSMS struct {
	ItemID         int64
	ConversationID int64
	Inserted       bool
	CodeReady      bool
}

// DeviceSyncApplyLiveSMS inserts only the normal projection at a fresh sequence. A newer
// history removal stays removed, and an already-present row must match exactly before it can
// be associated with a live arrival. A receipt fences retries whether history got there first.
func (s *Store) DeviceSyncApplyLiveSMS(ctx context.Context, peer, generation string, ch DeviceSyncChange,
	seenAt, replayCutoff int64, code bool) (DeviceSyncLiveSMS, error) {
	var applied DeviceSyncLiveSMS
	if !validDeviceSyncPeer(peer) || !deviceSyncHex(generation, 32) || !liveSMSChange(ch) {
		return applied, ErrDeviceSyncCursor
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return applied, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO most_device_sync_peer(id,generation) VALUES (?,?)
		ON CONFLICT(id) DO NOTHING`, peer, generation); err != nil {
		return applied, err
	}
	var saved string
	var cursor int64
	if err := tx.QueryRowContext(ctx, `SELECT generation,cursor FROM most_device_sync_peer WHERE id=?`, peer).Scan(&saved, &cursor); err != nil {
		return applied, err
	}
	if saved != "" && saved != generation {
		return applied, ErrDeviceSyncCursor
	}
	account, chat, item := deviceSyncProjectionIDs(peer, generation, ch)
	var body string
	var stamp int64
	var fromMe bool
	err = tx.QueryRowContext(ctx, `SELECT i.id,i.conversation_id,i.summary,i.ts,i.from_me
		FROM most_item i JOIN most_conversation c ON c.id=i.conversation_id AND c.account_id=i.account_id
		JOIN most_device_sync_account a ON a.account_id=i.account_id AND a.peer_id=?
		WHERE i.native_id=? AND i.account_id=? AND c.native_id=?`, peer, item, account, chat).
		Scan(&applied.ItemID, &applied.ConversationID, &body, &stamp, &fromMe)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return DeviceSyncLiveSMS{}, err
	}
	if errors.Is(err, sql.ErrNoRows) && ch.Sequence <= cursor ||
		err == nil && (fromMe || stamp != ch.Timestamp || body != ch.Body) {
		return DeviceSyncLiveSMS{}, nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM most_device_sync_live_sms WHERE seen_ts<?`, replayCutoff); err != nil {
		return DeviceSyncLiveSMS{}, err
	}
	receipt, err := tx.ExecContext(ctx, `INSERT INTO most_device_sync_live_sms(peer_id,item_native,sequence,seen_ts,code_offered)
		VALUES (?,?,?,?,?) ON CONFLICT(peer_id,item_native) DO UPDATE SET
		sequence=max(sequence,excluded.sequence),code_offered=excluded.code_offered
		WHERE code_offered=0 AND excluded.code_offered=1`, peer, item, ch.Sequence, seenAt, code)
	if err != nil {
		return DeviceSyncLiveSMS{}, err
	}
	if n, err := receipt.RowsAffected(); err != nil || n == 0 {
		return DeviceSyncLiveSMS{}, err
	}
	applied.CodeReady = code
	if applied.ItemID == 0 {
		if err := applyDeviceSyncChange(ctx, tx, peer, generation, ch); err != nil {
			return DeviceSyncLiveSMS{}, err
		}
		if err := tx.QueryRowContext(ctx, `SELECT id,conversation_id FROM most_item WHERE native_id=? AND account_id=?`,
			item, account).Scan(&applied.ItemID, &applied.ConversationID); err != nil {
			return DeviceSyncLiveSMS{}, err
		}
		applied.Inserted = true
	}
	if saved == "" {
		if _, err := tx.ExecContext(ctx, `UPDATE most_device_sync_peer SET generation=? WHERE id=?`, generation, peer); err != nil {
			return DeviceSyncLiveSMS{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return DeviceSyncLiveSMS{}, err
	}
	return applied, nil
}

func deviceSyncLiveSMSSequences(ctx context.Context, tx *sql.Tx, peer string, after int64) (map[string]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT item_native,sequence FROM most_device_sync_live_sms WHERE peer_id=? AND sequence>?`, peer, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sequences := make(map[string]int64)
	for rows.Next() {
		var item string
		var sequence int64
		if err := rows.Scan(&item, &sequence); err != nil {
			return nil, err
		}
		sequences[item] = sequence
	}
	return sequences, rows.Err()
}
