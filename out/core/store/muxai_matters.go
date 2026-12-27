package store

import (
	"context"
	"database/sql"
	"errors"
)

func (s *Store) withActiveMatterProfile(ctx context.Context, profile string, action func(*Store, *sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var active string
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(
		(SELECT value FROM most_pref WHERE scope = '' AND key = 'profile.active'), ''), ?)`, GlobalProfile).Scan(&active)
	if err != nil {
		return err
	}
	if active != profile {
		return ErrInboxFollowupProfile
	}
	if err := action(analyzerTxStore(s, tx), tx); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveMuxAIMatter verifies evidence in the same transaction as a revisioned Matter write.
func (s *Store) SaveMuxAIMatter(ctx context.Context, profile string, row InboxFollowup, ts int64, label string,
	refs []AnalyzerRef, validate func(*Store) error) (InboxFollowup, bool, error) {
	var wrote bool
	err := s.withActiveMatterProfile(ctx, profile, func(reader *Store, tx *sql.Tx) error {
		if err := validate(reader); err != nil {
			return err
		}
		if row.ID == 0 {
			for _, ref := range refs {
				id, err := existingIncomingMatter(ctx, tx, profile, row.Title, ref)
				if err != nil {
					return err
				}
				if id != 0 {
					row, err = reader.InboxFollowup(ctx, profile, id)
					return err
				}
			}
		} else {
			current, err := reader.InboxFollowup(ctx, profile, row.ID)
			if err != nil {
				return err
			}
			ts = max(ts, current.ActivityTS)
		}
		var err error
		row, err = saveInboxFollowupTx(ctx, tx, profile, row, ts, label)
		wrote = err == nil
		return err
	})
	return row, wrote && err == nil, err
}

func existingIncomingMatter(ctx context.Context, tx *sql.Tx, profile, title string, ref AnalyzerRef) (int64, error) {
	// Other Matters can use the same evidence. Match the title and exact source
	// from the initial revision so that a reopened or renamed Matter keeps its identity.
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT f.id FROM most_inbox_followup f
		JOIN most_inbox_followup_history h ON h.followup_id=f.id AND h.revision=1
		WHERE f.profile_id=? AND h.label='Created Matter'
		AND CASE WHEN json_valid(h.snapshot) THEN lower(trim(json_extract(h.snapshot,'$.title'))) END = lower(trim(?))
		AND EXISTS (SELECT 1
			FROM json_each(CASE WHEN json_valid(h.snapshot) THEN h.snapshot ELSE '{}' END, '$.sources') v
			WHERE json_extract(v.value,'$.ItemID')=? AND json_extract(v.value,'$.ConversationID')=?
			UNION ALL
			SELECT 1 FROM json_each(CASE WHEN json_valid(h.snapshot) THEN h.snapshot ELSE '{}' END, '$.links') v
			WHERE json_extract(v.value,'$.id')=? AND json_extract(v.value,'$.conversation_id')=?
			AND json_extract(v.value,'$.kind')='event')
		ORDER BY f.id LIMIT 1`, profile, title, ref.ItemID, ref.ConversationID, ref.ItemID, ref.ConversationID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// UpdateMatterTracking verifies and changes one local Tracking record in the
// same transaction, with the active profile pinned.
func (s *Store) UpdateMatterTracking(ctx context.Context, profile string, apply func(*Store) error) error {
	return s.withActiveMatterProfile(ctx, profile, func(reader *Store, _ *sql.Tx) error {
		return apply(reader)
	})
}
