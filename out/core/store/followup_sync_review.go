package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"most/core/followupsync"
)

var ErrFollowupSyncConflictChanged = errors.New("Follow-up conflict changed; reload the available versions")

type FollowupSyncAttempt struct {
	FollowupID int64
	Conflict   followupsync.Conflict
}

func saveFollowupSyncReview(ctx context.Context, tx *sql.Tx, record string, review followupsync.Review) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO most_followup_sync_review(id,record,field,outcome,proposal) VALUES(?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET outcome=excluded.outcome,proposal=excluded.proposal
		WHERE record=excluded.record AND field=excluded.field AND (outcome='queued' OR (outcome='attempted' AND excluded.outcome!='attempted'))`,
		review.Conflict, record, review.Field, review.Outcome, review.Text)
	return err
}

func followupSyncReview(ctx context.Context, q readQueryer, record, conflict string) (followupsync.Review, error) {
	review := followupsync.Review{Conflict: conflict}
	err := q.QueryRowContext(ctx, `SELECT field,outcome,proposal FROM most_followup_sync_review WHERE id=? AND record=?`, conflict, record).
		Scan(&review.Field, &review.Outcome, &review.Text)
	if errors.Is(err, sql.ErrNoRows) {
		return review, nil
	}
	return review, err
}

func (s *Store) FollowupSyncReview(ctx context.Context, id int64, conflict string) (followupsync.Review, error) {
	var record string
	err := s.queryer().QueryRowContext(ctx, `SELECT record FROM most_followup_sync_record WHERE followup_id=?`, id).Scan(&record)
	if errors.Is(err, sql.ErrNoRows) {
		return followupsync.Review{}, nil
	}
	if err != nil {
		return followupsync.Review{}, err
	}
	return followupSyncReview(ctx, s.queryer(), record, conflict)
}

// The active-profile check runs in the same transaction as marking a model attempt or a user edit.
func followupSyncActiveGroup(ctx context.Context, tx *sql.Tx) (followupSyncGroup, error) {
	group, err := followupSyncGroupOf(ctx, tx)
	if errors.Is(err, sql.ErrNoRows) {
		return group, ErrFollowupSyncDisabled
	}
	if err != nil {
		return group, err
	}
	var active string
	var enabled bool
	err = tx.QueryRowContext(ctx, `SELECT coalesce(nullif((SELECT value FROM most_pref WHERE scope='' AND key='profile.active'),''),?),
		EXISTS(SELECT 1 FROM most_followup_sync_peer WHERE enabled=1)`, GlobalProfile).Scan(&active, &enabled)
	if err != nil {
		return group, err
	}
	if active != GlobalProfile {
		return group, ErrInboxFollowupProfile
	}
	if !enabled {
		return group, ErrFollowupSyncDisabled
	}
	return group, nil
}

func matchingFollowupSyncConflict(state followupsync.State, recordID, conflictID string) (followupsync.Conflict, bool) {
	for _, conflict := range state.Conflicts(recordID) {
		if conflict.ID == conflictID {
			return conflict, true
		}
	}
	return followupsync.Conflict{}, false
}

func followupSyncModelEligible(state followupsync.State, record string) bool {
	status, ok := state.Value(followupsync.Lifecycle)
	return ok && status.Timestamp == 0 && !slices.ContainsFunc(state.Conflicts(record), func(c followupsync.Conflict) bool {
		return c.Field == followupsync.Lifecycle
	})
}

func (s *Store) ClaimFollowupSyncReview(ctx context.Context, device string) (*FollowupSyncAttempt, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	group, err := followupSyncActiveGroup(ctx, tx)
	if errors.Is(err, ErrFollowupSyncDisabled) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if group.device != device || group.coordinator != device {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT v.id,r.followup_id FROM most_followup_sync_review v
		JOIN most_followup_sync_record r ON r.record=v.record WHERE v.outcome='queued' AND r.followup_id IS NOT NULL
		ORDER BY r.followup_id,v.id LIMIT 16`)
	if err != nil {
		return nil, err
	}
	type candidate struct {
		id       string
		followup int64
	}
	var candidates []candidate
	for rows.Next() {
		var item candidate
		if err := rows.Scan(&item.id, &item.followup); err != nil {
			rows.Close()
			return nil, err
		}
		candidates = append(candidates, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, candidate := range candidates {
		record, f, state, err := eligibleFollowupSyncConflict(ctx, tx, candidate.followup)
		if err != nil && !errors.Is(err, ErrFollowupSyncConflictChanged) {
			return nil, err
		}
		conflict, exists := matchingFollowupSyncConflict(state, record, candidate.id)
		if err != nil || !exists || !followupSyncModelEligible(state, record) {
			// Keep this conflict available for human review without scanning it every host tick.
			if _, err := tx.ExecContext(ctx, `UPDATE most_followup_sync_review SET outcome='needs_review' WHERE id=? AND outcome='queued'`, candidate.id); err != nil {
				return nil, err
			}
			continue
		}
		review := followupsync.Review{Conflict: conflict.ID, Field: conflict.Field, Outcome: followupsync.ReviewAttempted}
		if err := appendFollowupSyncOperation(ctx, tx, group, f.ID, state, followupsync.Operation{Record: record, Review: &review}); err != nil {
			return nil, err
		}
		return &FollowupSyncAttempt{FollowupID: f.ID, Conflict: conflict}, tx.Commit()
	}
	return nil, tx.Commit()
}

func eligibleFollowupSyncConflict(ctx context.Context, tx *sql.Tx, id int64) (string, InboxFollowup, followupsync.State, error) {
	f, err := scanInboxFollowup(tx.QueryRowContext(ctx, `SELECT id,revision,activity_ts,snapshot FROM most_inbox_followup WHERE profile_id=? AND id=?`, GlobalProfile, id))
	if err != nil {
		return "", f, followupsync.State{}, err
	}
	eligible, err := followupSyncEligible(ctx, tx, f.InboxFollowupState)
	if err != nil {
		return "", f, followupsync.State{}, err
	}
	if !eligible {
		return "", f, followupsync.State{}, ErrFollowupSyncConflictChanged
	}
	record, _, state, err := followupSyncState(ctx, tx, "followup_id", id)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrFollowupSyncConflictChanged
	}
	return record, f, state, err
}

func (s *Store) FinishFollowupSyncReview(ctx context.Context, device string, id int64, result followupsync.Review, now int64) error {
	if !result.Valid() || result.Outcome != followupsync.ReviewProposed && result.Outcome != followupsync.ReviewRequired {
		return followupsync.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	group, err := followupSyncActiveGroup(ctx, tx)
	if err != nil {
		return err
	}
	if group.device != device || group.coordinator != device {
		return ErrFollowupSyncScope
	}
	record, f, state, err := eligibleFollowupSyncConflict(ctx, tx, id)
	if err != nil {
		return err
	}
	conflict, exists := matchingFollowupSyncConflict(state, record, result.Conflict)
	if !exists || conflict.Field != result.Field || !followupSyncModelEligible(state, record) {
		return ErrFollowupSyncConflictChanged
	}
	previous, err := followupSyncReview(ctx, tx, record, conflict.ID)
	if err != nil {
		return err
	}
	if previous.Outcome != followupsync.ReviewAttempted {
		return ErrFollowupSyncConflictChanged
	}
	shown, _ := state.Value(conflict.Field)
	if result.Outcome == followupsync.ReviewProposed && shown.Text != result.Text {
		lossless, err := followupSyncLosslessMerge(ctx, tx, record, conflict, result.Text)
		if err != nil {
			return err
		}
		if lossless {
			result.Outcome = followupsync.ReviewApplied
		}
	}
	if err := appendFollowupSyncOperation(ctx, tx, group, f.ID, state, followupsync.Operation{Record: record, Review: &result}); err != nil {
		return err
	}
	if result.Outcome == followupsync.ReviewApplied {
		patch := followupsync.Operation{Record: record, Seen: state.Seen,
			Patch: map[followupsync.Field]followupsync.Value{conflict.Field: {Text: result.Text}}}
		if err := appendFollowupSyncOperation(ctx, tx, group, f.ID, state, patch); err != nil {
			return err
		}
		if _, _, err := materializeFollowupSync(ctx, tx, f.ID, state, now, "Reconciled device edits"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func followupSyncLosslessMerge(ctx context.Context, tx *sql.Tx, record string, conflict followupsync.Conflict, proposal string) (bool, error) {
	if conflict.Field != followupsync.Content && conflict.Field != followupsync.Progress || len(conflict.Variants) != 2 {
		return false, nil
	}
	a, b := conflict.Variants[0], conflict.Variants[1]
	if proposal == a.Value.Text && followupSyncParagraphExtension(a.Value.Text, b.Value.Text) != "" ||
		proposal == b.Value.Text && followupSyncParagraphExtension(b.Value.Text, a.Value.Text) != "" {
		return true, nil
	}
	// A common base must come from the journal and have been observed by both editors.
	const historyLimit = 64
	rows, err := tx.QueryContext(ctx, `SELECT operation FROM most_followup_sync_edit WHERE record=? LIMIT ?`, record, historyLimit+1)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var base followupsync.State
	for scanned := 0; rows.Next(); scanned++ {
		if scanned == historyLimit {
			return false, nil
		}
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return false, err
		}
		op, err := followupsync.Decode([]byte(raw))
		if err != nil {
			return false, err
		}
		if a.Seen[op.Dot.Writer] >= op.Dot.Sequence && b.Seen[op.Dot.Writer] >= op.Dot.Sequence && op.Review == nil {
			if err := base.Apply(op); err != nil {
				return false, err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	baseline, ok := base.Value(conflict.Field)
	if !ok || slices.ContainsFunc(base.Conflicts(record), func(other followupsync.Conflict) bool { return other.Field == conflict.Field }) {
		return false, nil
	}
	first := followupSyncParagraphExtension(a.Value.Text, baseline.Text)
	second := followupSyncParagraphExtension(b.Value.Text, baseline.Text)
	if first == "" || second == "" || first == second {
		return false, nil
	}
	return proposal == a.Value.Text+"\n\n"+second || proposal == b.Value.Text+"\n\n"+first, nil
}

func followupSyncParagraphExtension(text, original string) string {
	if strings.TrimSpace(original) == "" || strings.TrimSpace(original) != original {
		return ""
	}
	addition, found := strings.CutPrefix(text, original+"\n\n")
	if !found || strings.TrimSpace(addition) != addition {
		return ""
	}
	return addition
}

func (s *Store) ResolveFollowupSyncConflict(ctx context.Context, id int64, conflictID string, value followupsync.Value, now int64) (InboxFollowup, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return InboxFollowup{}, err
	}
	defer tx.Rollback()
	group, err := followupSyncActiveGroup(ctx, tx)
	if err != nil {
		return InboxFollowup{}, err
	}
	record, f, state, err := eligibleFollowupSyncConflict(ctx, tx, id)
	if err != nil {
		return f, err
	}
	conflict, exists := matchingFollowupSyncConflict(state, record, conflictID)
	if !exists {
		return f, ErrFollowupSyncConflictChanged
	}
	if !slices.ContainsFunc(conflict.Variants, func(v followupsync.Variant) bool { return v.Value == value }) {
		review, err := followupSyncReview(ctx, tx, record, conflictID)
		if err != nil {
			return f, err
		}
		if review.Outcome != followupsync.ReviewProposed || review.Field != conflict.Field ||
			value != (followupsync.Value{Text: review.Text}) || !followupSyncModelEligible(state, record) {
			return f, ErrFollowupSyncConflictChanged
		}
	}
	op := followupsync.Operation{Record: record, Seen: state.Seen, Patch: map[followupsync.Field]followupsync.Value{conflict.Field: value}}
	if err := appendFollowupSyncOperation(ctx, tx, group, f.ID, state, op); err != nil {
		return f, err
	}
	f, _, err = materializeFollowupSync(ctx, tx, f.ID, state, now, "Resolved device edits")
	if err != nil {
		return f, err
	}
	return f, tx.Commit()
}
