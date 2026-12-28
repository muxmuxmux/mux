package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"most/core/followupsync"
)

var (
	ErrFollowupSyncDisabled = followupsync.ErrDisabled
	ErrFollowupSyncScope    = errors.New("choose the same Follow-up coordinator on both devices")
	ErrFollowupSyncCursor   = errors.New("Follow-up sync cursor does not match the saved stream")
)

type followupSyncGroup struct {
	device, coordinator, generation string
	bootstrapAfter                  int64
}

type FollowupSyncGrant struct {
	Coordinator string `json:"coordinator"`
	Local       bool   `json:"local"`
}

func followupSyncGroupOf(ctx context.Context, q readQueryer) (followupSyncGroup, error) {
	var group followupSyncGroup
	err := q.QueryRowContext(ctx, `SELECT device,coordinator,generation,bootstrap_after FROM most_followup_sync_group WHERE id=1`).
		Scan(&group.device, &group.coordinator, &group.generation, &group.bootstrapAfter)
	return group, err
}

func newFollowupSyncID() (string, error) {
	var id [16]byte
	_, err := rand.Read(id[:])
	return hex.EncodeToString(id[:]), err
}

// SetFollowupSync records explicit consent independently of the existing history and chat grants.
// A coordinator may enroll multiple direct peers; a companion admits only its coordinator.
func (s *Store) SetFollowupSync(ctx context.Context, device, peer, coordinator string, enabled bool) error {
	return s.setFollowupSync(ctx, device, peer, coordinator, enabled, false)
}

func (s *Store) EnableFollowupSyncDefault(ctx context.Context, device, peer, coordinator string) error {
	return s.setFollowupSync(ctx, device, peer, coordinator, true, true)
}

// FollowupSyncDefault reports the exact saved role and whether this link was explicitly disabled.
// A missing peer row has never selected a setting; an existing disabled row must stay disabled.
func (s *Store) FollowupSyncDefault(ctx context.Context, device, peer string) (coordinator string, enabled, disabled bool, err error) {
	if !deviceSyncHex(device, 64) || !deviceSyncHex(peer, 64) || device == peer {
		return "", false, false, ErrFollowupSyncScope
	}
	err = s.queryer().QueryRowContext(ctx, `SELECT enabled FROM most_followup_sync_peer WHERE peer=?`, peer).Scan(&enabled)
	if err == nil && !enabled {
		return "", false, true, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", false, false, err
	}
	group, err := followupSyncGroupOf(ctx, s.queryer())
	if errors.Is(err, sql.ErrNoRows) {
		if enabled {
			return "", false, false, ErrFollowupSyncScope
		}
		return "", false, false, nil
	}
	if err != nil {
		return "", false, false, err
	}
	if group.device != device || group.coordinator != device && group.coordinator != peer {
		return "", false, false, ErrFollowupSyncScope
	}
	return group.coordinator, enabled, false, nil
}

func (s *Store) setFollowupSync(ctx context.Context, device, peer, coordinator string, enabled, useDefault bool) error {
	if !deviceSyncHex(device, 64) || !deviceSyncHex(peer, 64) || device == peer ||
		enabled && coordinator != device && coordinator != peer {
		return ErrFollowupSyncScope
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if !enabled {
		if _, err := tx.ExecContext(ctx, `UPDATE most_followup_sync_peer SET enabled=0 WHERE peer=?`, peer); err != nil {
			return err
		}
		return tx.Commit()
	}
	var alreadyEnabled bool
	if useDefault {
		err := tx.QueryRowContext(ctx, `SELECT enabled FROM most_followup_sync_peer WHERE peer=?`, peer).Scan(&alreadyEnabled)
		if err == nil && !alreadyEnabled {
			return ErrFollowupSyncDisabled
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	group, err := followupSyncGroupOf(ctx, tx)
	if errors.Is(err, sql.ErrNoRows) {
		if alreadyEnabled {
			return ErrFollowupSyncScope
		}
		generation, err := newFollowupSyncID()
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO most_followup_sync_group(id,device,coordinator,generation) VALUES(1,?,?,?)`,
			device, coordinator, generation); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if group.device != device || group.coordinator != coordinator {
		return ErrFollowupSyncScope
	}
	if alreadyEnabled {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO most_followup_sync_peer(peer,enabled) VALUES(?,1)
		ON CONFLICT(peer) DO UPDATE SET enabled=1`, peer); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) FollowupSyncGrant(ctx context.Context, device, peer string) (FollowupSyncGrant, error) {
	if !deviceSyncHex(device, 64) || !deviceSyncHex(peer, 64) || device == peer {
		return FollowupSyncGrant{}, ErrFollowupSyncScope
	}
	var grant FollowupSyncGrant
	err := s.queryer().QueryRowContext(ctx, `SELECT g.coordinator,g.device=g.coordinator FROM most_followup_sync_group g
		JOIN most_followup_sync_peer p ON p.peer=? AND p.enabled=1 WHERE g.device=?`, peer, device).
		Scan(&grant.Coordinator, &grant.Local)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrFollowupSyncDisabled
	}
	return grant, err
}

func (s *Store) FollowupSyncConflicts(ctx context.Context, profile string, id int64) ([]followupsync.Conflict, error) {
	if profile != GlobalProfile {
		return nil, nil
	}
	var record, raw string
	err := s.queryer().QueryRowContext(ctx, `SELECT record,state FROM most_followup_sync_record WHERE followup_id=?`, id).Scan(&record, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var state followupsync.State
	if err = json.Unmarshal([]byte(raw), &state); err != nil {
		return nil, err
	}
	return state.Conflicts(record), nil
}

func followupSyncValues(state InboxFollowupState) map[followupsync.Field]followupsync.Value {
	return map[followupsync.Field]followupsync.Value{
		followupsync.Title: {Text: state.Title}, followupsync.Progress: {Text: state.Progress},
		followupsync.Content: {Text: state.Content}, followupsync.Summary: {Text: state.Summary},
		followupsync.NextAction: {Text: state.NextAction}, followupsync.Due: {Timestamp: state.DueTS},
		followupsync.Lifecycle: {Text: state.Status, Timestamp: state.ClosedTS},
	}
}

func followupSyncState(ctx context.Context, tx *sql.Tx, column string, key any) (record string, localID int64, state followupsync.State, err error) {
	var raw string
	err = tx.QueryRowContext(ctx, `SELECT record,coalesce(followup_id,0),state FROM most_followup_sync_record WHERE `+column+`=?`, key).
		Scan(&record, &localID, &raw)
	if err == nil {
		err = json.Unmarshal([]byte(raw), &state)
	}
	return
}

func setFollowupSyncState(ctx context.Context, tx *sql.Tx, record string, id int64, state followupsync.State) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO most_followup_sync_record(record,followup_id,state) VALUES(?,nullif(?,0),?)
		ON CONFLICT(record) DO UPDATE SET followup_id=excluded.followup_id,state=excluded.state`, record, id, string(data))
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM most_followup_sync_review WHERE record=? AND outcome='queued'`, record); err != nil {
		return err
	}
	for _, conflict := range state.Conflicts(record) {
		if conflict.Field.IsText() {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO most_followup_sync_review(id,record,field,outcome) VALUES(?,?,?,'queued')`,
				conflict.ID, record, conflict.Field); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeLocalFollowupSync(ctx context.Context, tx *sql.Tx, f InboxFollowup) error {
	group, err := followupSyncGroupOf(ctx, tx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return recordFollowupEdit(ctx, tx, group, f)
}

func recordFollowupEdit(ctx context.Context, tx *sql.Tx, group followupSyncGroup, f InboxFollowup) error {
	eligible, err := followupSyncEligible(ctx, tx, f.InboxFollowupState)
	if err != nil || !eligible {
		return err
	}
	id, _, state, err := followupSyncState(ctx, tx, "followup_id", f.ID)
	if errors.Is(err, sql.ErrNoRows) {
		id, err = newFollowupSyncID()
	}
	if err != nil {
		return err
	}
	patch := followupSyncValues(f.InboxFollowupState)
	for field, val := range patch {
		if previous, found := state.Value(field); found && previous == val {
			delete(patch, field)
		}
	}
	if len(patch) == 0 {
		return nil
	}
	op := followupsync.Operation{Record: id, Seen: state.Seen, Patch: patch}
	err = appendFollowupSyncOperation(ctx, tx, group, f.ID, state, op)
	if errors.Is(err, followupsync.ErrInvalid) {
		// An old local Follow-up that is outside the portable size/field rules stays locally editable.
		return nil
	}
	return err
}

func appendFollowupSyncOperation(ctx context.Context, tx *sql.Tx, group followupSyncGroup, id int64, state followupsync.State, op followupsync.Operation) error {
	var sequence int64
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(writer_seq),0) FROM most_followup_sync_edit WHERE writer=?`, group.device).
		Scan(&sequence); err != nil {
		return err
	}
	op.Dot = followupsync.Dot{Writer: group.device, Sequence: sequence + 1}
	raw, err := op.Encode()
	if err != nil {
		return err
	}
	if op.Review == nil {
		if err := state.Apply(op); err != nil {
			return err
		}
		if err := setFollowupSyncState(ctx, tx, op.Record, id, state); err != nil {
			return err
		}
	} else if err := saveFollowupSyncReview(ctx, tx, op.Record, *op.Review); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO most_followup_sync_edit(writer,writer_seq,record,operation) VALUES(?,?,?,?)`,
		op.Dot.Writer, op.Dot.Sequence, op.Record, string(raw))
	return err
}

func bootstrapFollowupSync(ctx context.Context, tx *sql.Tx, group followupSyncGroup) error {
	rows, err := tx.QueryContext(ctx, `SELECT id,revision,activity_ts,snapshot FROM most_inbox_followup
		WHERE profile_id=? AND id>? ORDER BY id LIMIT 24`, GlobalProfile, group.bootstrapAfter)
	if err != nil {
		return err
	}
	var followups []InboxFollowup
	for rows.Next() {
		f, err := scanInboxFollowup(rows)
		if err != nil {
			rows.Close()
			return err
		}
		followups = append(followups, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(followups) == 0 {
		return nil
	}
	for _, f := range followups {
		if err := recordFollowupEdit(ctx, tx, group, f); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE most_followup_sync_group SET bootstrap_after=? WHERE id=1`, followups[len(followups)-1].ID)
	return err
}

func materializeFollowupSync(ctx context.Context, tx *sql.Tx, id int64, state followupsync.State, now int64, label string) (InboxFollowup, bool, error) {
	title, hasTitle := state.Value(followupsync.Title)
	lifecycle, hasLifecycle := state.Value(followupsync.Lifecycle)
	if !hasTitle || !hasLifecycle {
		return InboxFollowup{}, false, nil
	}
	var current InboxFollowup
	if id != 0 {
		var err error
		current, err = scanInboxFollowup(tx.QueryRowContext(ctx, `SELECT id,revision,activity_ts,snapshot FROM most_inbox_followup WHERE profile_id=? AND id=?`, GlobalProfile, id))
		if err != nil {
			return current, false, err
		}
		eligible, err := followupSyncEligible(ctx, tx, current.InboxFollowupState)
		if err != nil || !eligible {
			return current, false, err
		}
	}
	progress, _ := state.Value(followupsync.Progress)
	content, _ := state.Value(followupsync.Content)
	summary, _ := state.Value(followupsync.Summary)
	next, _ := state.Value(followupsync.NextAction)
	due, _ := state.Value(followupsync.Due)
	if current.ID != 0 && current.Title == title.Text && current.Status == lifecycle.Text && current.ClosedTS == lifecycle.Timestamp &&
		current.Progress == progress.Text && current.Content == content.Text && current.Summary == summary.Text &&
		current.NextAction == next.Text && current.DueTS == due.Timestamp {
		return current, true, nil
	}
	current.Title, current.Status, current.ClosedTS = title.Text, lifecycle.Text, lifecycle.Timestamp
	current.Progress, current.Content, current.Summary, current.NextAction, current.DueTS = progress.Text, content.Text, summary.Text, next.Text, due.Timestamp
	if now <= 0 {
		now = time.Now().UnixMilli()
	}
	current, err := writeInboxFollowupTx(ctx, tx, GlobalProfile, current, now, label)
	return current, err == nil, err
}
