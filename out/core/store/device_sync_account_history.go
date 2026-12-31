package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

const deviceSyncAccountCheckpointPrefix = "devicesync.account.history:"

type DeviceSyncAccountCursor struct {
	Generation string
	After      int64
	PeerAfter  int64
}

type deviceSyncAccountCheckpoint struct {
	Scope      string `json:"scope"`
	Cursor     int64  `json:"cursor"`
	PeerCursor int64  `json:"peer_cursor"`
}

func deviceSyncAccountCheckpointsPrefix(peer, generation string) string {
	return deviceSyncAccountCheckpointPrefix + peer + ":" + generation + ":"
}

func parseDeviceSyncAccountCheckpoint(raw string) (deviceSyncAccountCheckpoint, error) {
	var checkpoint deviceSyncAccountCheckpoint
	err := json.Unmarshal([]byte(raw), &checkpoint)
	if err != nil || !deviceSyncHex(checkpoint.Scope, 64) || checkpoint.Cursor < 0 || checkpoint.PeerCursor < 0 {
		return checkpoint, ErrDeviceSyncCursor
	}
	return checkpoint, nil
}

func readDeviceSyncAccountCheckpoint(ctx context.Context, q readQueryer, key, scope string) (deviceSyncAccountCheckpoint, error) {
	var raw string
	err := q.QueryRowContext(ctx, `SELECT value FROM most_meta WHERE key=?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return deviceSyncAccountCheckpoint{Scope: scope}, nil
	}
	if err != nil {
		return deviceSyncAccountCheckpoint{}, err
	}
	checkpoint, err := parseDeviceSyncAccountCheckpoint(raw)
	if err == nil && checkpoint.Scope != scope {
		err = ErrDeviceSyncCursor
	}
	return checkpoint, err
}

// The ordinary stream honors each scoped checkpoint to prevent applying earlier edits or
// reintroducing removed rows while the ordinary peer cursor catches up.
func readDeviceSyncAccountCheckpoints(ctx context.Context, q readQueryer, peer, generation string, cursor int64) (map[string]deviceSyncAccountCheckpoint, error) {
	prefix := deviceSyncAccountCheckpointsPrefix(peer, generation)
	rows, err := q.QueryContext(ctx, `SELECT key,value FROM most_meta WHERE key>=? AND key<?`, prefix, prefix+"g")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	checkpoints := make(map[string]deviceSyncAccountCheckpoint)
	for rows.Next() {
		var key, raw string
		if err := rows.Scan(&key, &raw); err != nil {
			return nil, err
		}
		checkpoint, err := parseDeviceSyncAccountCheckpoint(raw)
		if err != nil || !deviceSyncHex(key[len(prefix):], 64) {
			return nil, ErrDeviceSyncCursor
		}
		checkpoints[key[len(prefix):]] = checkpoint.atPeerCursor(cursor)
	}
	return checkpoints, rows.Err()
}

func (checkpoint deviceSyncAccountCheckpoint) atPeerCursor(cursor int64) deviceSyncAccountCheckpoint {
	if checkpoint.PeerCursor != cursor {
		// An older version can advance the ordinary cursor without preserving an advanced scoped
		// row. Resume from the ordinary cursor and replay the remaining account changes.
		checkpoint.PeerCursor, checkpoint.Cursor = cursor, cursor
	}
	return checkpoint
}

func saveDeviceSyncAccountCheckpoint(ctx context.Context, tx *sql.Tx, key string, checkpoint deviceSyncAccountCheckpoint) error {
	raw, err := json.Marshal(checkpoint)
	if err != nil {
		return err
	}
	return setMeta(ctx, tx, key, string(raw))
}

func advanceDeviceSyncAccountCheckpoints(ctx context.Context, tx *sql.Tx, peer, generation string, cursor int64, checkpoints map[string]deviceSyncAccountCheckpoint) error {
	prefix := deviceSyncAccountCheckpointsPrefix(peer, generation)
	for account, checkpoint := range checkpoints {
		checkpoint.PeerCursor = cursor
		if err := saveDeviceSyncAccountCheckpoint(ctx, tx, prefix+account, checkpoint); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) DeviceSyncAccountPosition(ctx context.Context, peer string, account *Account, scope string) (DeviceSyncAccountCursor, error) {
	var cursor DeviceSyncAccountCursor
	if !deviceSyncHex(peer, 64) || !canonicalDeviceSyncLogin(account) || !deviceSyncHex(scope, 64) {
		return cursor, ErrDeviceSyncCursor
	}
	q := s.queryer()
	err := q.QueryRowContext(ctx, `SELECT generation,cursor FROM most_device_sync_peer WHERE id=?`, peer).
		Scan(&cursor.Generation, &cursor.PeerAfter)
	if errors.Is(err, sql.ErrNoRows) {
		return cursor, nil
	}
	if err != nil || cursor.Generation == "" {
		return cursor, err
	}
	key := deviceSyncAccountCheckpointsPrefix(peer, cursor.Generation) + deviceSyncAccountKey(cursor.Generation, account.ID)
	checkpoint, err := readDeviceSyncAccountCheckpoint(ctx, q, key, scope)
	cursor.After = max(cursor.PeerAfter, checkpoint.atPeerCursor(cursor.PeerAfter).Cursor)
	return cursor, err
}

func (s *Store) DeviceSyncExportAccount(ctx context.Context, account *Account, cursor DeviceSyncAccountCursor, limit int) (DeviceSyncBatch, error) {
	if !canonicalDeviceSyncLogin(account) || (cursor.Generation != "" && !deviceSyncHex(cursor.Generation, 32)) {
		return DeviceSyncBatch{}, ErrDeviceSyncCursor
	}
	return s.deviceSyncExport(ctx, cursor.After, limit, account.ID, cursor.Generation, cursor.PeerAfter)
}

// DeviceSyncApplyAccount commits an account page and its checkpoint under the existing peer
// provenance, leaving the whole-peer cursor untouched. It invokes no ingress or provider hooks.
func (s *Store) DeviceSyncApplyAccount(ctx context.Context, peer string, account *Account, scope string, batch DeviceSyncBatch) (int, error) {
	if !deviceSyncHex(peer, 64) || !canonicalDeviceSyncLogin(account) || !deviceSyncHex(scope, 64) ||
		!deviceSyncHex(batch.Generation, 32) || batch.After < 0 || batch.Cursor < batch.After || len(batch.Changes) > deviceSyncMaxChanges {
		return 0, ErrDeviceSyncCursor
	}
	accountKey := deviceSyncAccountKey(batch.Generation, account.ID)
	last := batch.After
	for _, change := range batch.Changes {
		if change.Account != accountKey || (!change.Removed && change.Network != account.Network) ||
			change.Sequence <= last || change.Sequence > batch.Cursor || !validDeviceSyncChange(change) {
			return 0, ErrDeviceSyncCursor
		}
		last = change.Sequence
	}
	if last != batch.Cursor || (batch.More && last == batch.After) {
		return 0, ErrDeviceSyncCursor
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO most_device_sync_peer(id) VALUES (?)`, peer); err != nil {
		return 0, err
	}
	var generation string
	var peerCursor int64
	if err := tx.QueryRowContext(ctx, `SELECT generation,cursor FROM most_device_sync_peer WHERE id=?`, peer).
		Scan(&generation, &peerCursor); err != nil {
		return 0, err
	}
	if generation != "" && generation != batch.Generation {
		return 0, ErrDeviceSyncCursor
	}
	key := deviceSyncAccountCheckpointsPrefix(peer, batch.Generation) + accountKey
	checkpoint, err := readDeviceSyncAccountCheckpoint(ctx, tx, key, scope)
	if err != nil {
		return 0, err
	}
	checkpoint = checkpoint.atPeerCursor(peerCursor)
	covered := max(peerCursor, checkpoint.Cursor)
	if batch.After > covered {
		return 0, ErrDeviceSyncCursor
	}
	applied := 0
	for _, change := range batch.Changes {
		if change.Sequence <= covered {
			continue
		}
		if err := applyDeviceSyncChange(ctx, tx, peer, batch.Generation, change); err != nil {
			return 0, err
		}
		applied++
	}
	checkpoint.Cursor = max(checkpoint.Cursor, batch.Cursor)
	if err := saveDeviceSyncAccountCheckpoint(ctx, tx, key, checkpoint); err != nil {
		return 0, err
	}
	if generation == "" {
		if _, err := tx.ExecContext(ctx, `UPDATE most_device_sync_peer SET generation=? WHERE id=?`, batch.Generation, peer); err != nil {
			return 0, err
		}
	}
	return applied, tx.Commit()
}
