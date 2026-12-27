package store

import (
	"context"
	"database/sql"
	"errors"

	"most/core/followupsync"
)

func followupSyncPosition(ctx context.Context, q readQueryer, group followupSyncGroup, device, peer string) (followupsync.Cursor, error) {
	var cursor followupsync.Cursor
	if !deviceSyncHex(device, 64) || !deviceSyncHex(peer, 64) || peer == device || device != group.device ||
		(group.device != group.coordinator && peer != group.coordinator) {
		return cursor, ErrFollowupSyncScope
	}
	err := q.QueryRowContext(ctx, `SELECT generation,cursor FROM most_followup_sync_peer WHERE peer=? AND enabled=1`, peer).
		Scan(&cursor.Generation, &cursor.After)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrFollowupSyncDisabled
	}
	return cursor, err
}

func (s *Store) FollowupSyncRequest(ctx context.Context, device, peer string) (followupsync.Request, error) {
	group, err := followupSyncGroupOf(ctx, s.queryer())
	if errors.Is(err, sql.ErrNoRows) {
		return followupsync.Request{}, ErrFollowupSyncDisabled
	}
	if err != nil {
		return followupsync.Request{}, err
	}
	cursor, err := followupSyncPosition(ctx, s.queryer(), group, device, peer)
	return followupsync.Request{Version: followupsync.Version, Coordinator: group.coordinator, Cursor: cursor}, err
}

func (s *Store) FollowupSyncExport(ctx context.Context, device, peer string, request followupsync.Request) (followupsync.Batch, error) {
	var batch followupsync.Batch
	if !request.Valid() {
		return batch, followupsync.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return batch, err
	}
	defer tx.Rollback()
	group, err := followupSyncGroupOf(ctx, tx)
	if errors.Is(err, sql.ErrNoRows) {
		return batch, ErrFollowupSyncDisabled
	}
	if err != nil {
		return batch, err
	}
	if _, err := followupSyncPosition(ctx, tx, group, device, peer); err != nil {
		return batch, err
	}
	if request.Coordinator != group.coordinator {
		return batch, ErrFollowupSyncScope
	}
	var high int64
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(seq),0) FROM most_followup_sync_edit`).Scan(&high); err != nil {
		return batch, err
	}
	if request.Cursor.After > high || request.Cursor.Generation != "" && request.Cursor.Generation != group.generation {
		return batch, ErrFollowupSyncCursor
	}
	if err := bootstrapFollowupSync(ctx, tx, group); err != nil {
		return batch, err
	}
	batch = followupsync.Batch{Version: followupsync.Version, Coordinator: group.coordinator, Generation: group.generation,
		After: request.Cursor.After, Next: request.Cursor.After, Changes: []followupsync.Change{}}
	rows, err := tx.QueryContext(ctx, `SELECT e.seq,e.writer,e.operation,coalesce(f.snapshot,'') FROM most_followup_sync_edit e
		JOIN most_followup_sync_record r ON r.record=e.record
		LEFT JOIN most_inbox_followup f ON f.id=r.followup_id AND f.profile_id=?
		WHERE e.seq>? ORDER BY e.seq LIMIT ?`, GlobalProfile, batch.After, followupsync.MaxPageEdits+1)
	if err != nil {
		return batch, err
	}
	type entry struct {
		seq                         int64
		writer, operation, snapshot string
	}
	var queued []entry
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.seq, &e.writer, &e.operation, &e.snapshot); err != nil {
			rows.Close()
			return batch, err
		}
		queued = append(queued, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return batch, err
	}
	used := 512 // envelope and per-record separators
	for i, e := range queued {
		if i == followupsync.MaxPageEdits {
			batch.More = true
			break
		}
		if e.snapshot != "" && (group.coordinator == device || e.writer == device) {
			state, err := decodeInboxFollowup(e.snapshot)
			if err != nil {
				return batch, err
			}
			eligible, err := followupSyncEligible(ctx, tx, state)
			if err != nil {
				return batch, err
			}
			if eligible {
				if used+len(e.operation)+64 > followupsync.MaxPageBytes {
					batch.More = true
					break
				}
				batch.Changes = append(batch.Changes, followupsync.Change{Sequence: e.seq, Operation: []byte(e.operation)})
				used += len(e.operation) + 64
			}
		}
		batch.Next = e.seq
	}
	if _, err := batch.Encode(); err != nil {
		return batch, err
	}
	return batch, tx.Commit()
}

func (s *Store) FollowupSyncApply(ctx context.Context, device, peer string, batch followupsync.Batch, now int64) ([]InboxFollowup, error) {
	if _, err := batch.Encode(); err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	group, err := followupSyncGroupOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	previous, err := followupSyncPosition(ctx, tx, group, device, peer)
	if err != nil {
		return nil, err
	}
	if batch.Coordinator != group.coordinator || previous.Generation != "" && previous.Generation != batch.Generation {
		return nil, ErrFollowupSyncCursor
	}
	if batch.Next <= previous.After && previous.Generation != "" {
		return nil, nil
	}
	if batch.After != previous.After {
		return nil, ErrFollowupSyncCursor
	}
	var changed []InboxFollowup
	for _, change := range batch.Changes {
		op, err := followupsync.Decode(change.Operation)
		if err != nil || group.coordinator == device && op.Dot.Writer != peer || op.Review != nil && op.Dot.Writer != group.coordinator {
			return nil, followupsync.ErrInvalid
		}
		var known string
		err = tx.QueryRowContext(ctx, `SELECT operation FROM most_followup_sync_edit WHERE writer=? AND writer_seq=?`,
			op.Dot.Writer, op.Dot.Sequence).Scan(&known)
		if err == nil {
			if known != string(change.Operation) {
				return nil, ErrFollowupSyncCursor
			}
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if op.Dot.Writer == device {
			return nil, ErrFollowupSyncCursor
		}
		_, id, state, err := followupSyncState(ctx, tx, "record", op.Record)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if err := state.Apply(op); err != nil {
			return nil, err
		}
		record, eligible, err := materializeFollowupSync(ctx, tx, id, state, now, "Synced from your device")
		if err != nil {
			return nil, err
		}
		// A concurrent variant can require review even if the displayed value stayed the same.
		if eligible {
			changed = append(changed, record)
		}
		if err := setFollowupSyncState(ctx, tx, op.Record, record.ID, state); err != nil {
			return nil, err
		}
		if op.Review != nil {
			if err := saveFollowupSyncReview(ctx, tx, op.Record, *op.Review); err != nil {
				return nil, err
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO most_followup_sync_edit(writer,writer_seq,record,operation) VALUES(?,?,?,?)`,
			op.Dot.Writer, op.Dot.Sequence, op.Record, string(change.Operation)); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE most_followup_sync_peer SET generation=?,cursor=? WHERE peer=?`, batch.Generation, batch.Next, peer); err != nil {
		return nil, err
	}
	return changed, tx.Commit()
}
