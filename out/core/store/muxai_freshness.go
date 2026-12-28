package store

import (
	"context"
	"time"
)

const personalInstructionObservationInterval = int64(24 * time.Hour / time.Millisecond)

type PersonalInstructionObservation struct {
	FirstEvaluation int64 `json:"first_evaluation"`
	LastEvaluation  int64 `json:"last_evaluation"`
	LastMatch       int64 `json:"last_match,omitempty"`
}

// WithEvaluation coalesces repeated inspections without losing the day's first match.
func (o PersonalInstructionObservation) WithEvaluation(now int64, matched bool) PersonalInstructionObservation {
	if now <= 0 || now < o.LastEvaluation || now < o.LastMatch {
		return o
	}
	if o.FirstEvaluation <= 0 {
		o.FirstEvaluation = now
	}
	if o.LastEvaluation == 0 || now-o.LastEvaluation >= personalInstructionObservationInterval {
		o.LastEvaluation = now
	}
	if matched && (o.LastMatch == 0 || now-o.LastMatch >= personalInstructionObservationInterval) {
		o.LastMatch = now
		o.LastEvaluation = now
	}
	return o
}

type PersonalInstructionEvaluation struct {
	ID       int64
	Revision int64
	Matched  bool
}

// RecordPersonalInstructionEvaluations writes at most one document for all
// observations of this call. Edits and profile changes invalidate old results.
func (s *Store) RecordPersonalInstructionEvaluations(ctx context.Context, profile string, now int64, evaluations []PersonalInstructionEvaluation) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	doc, err := editablePersonalInstructions(ctx, tx, profile)
	if err != nil {
		return false, err
	}
	changed := false
	for _, row := range doc.Entries {
		if !row.Enabled || row.Source == "" && row.Contains == "" {
			continue
		}
		for _, evaluation := range evaluations {
			if evaluation.ID != row.ID || evaluation.Revision != row.Revision {
				continue
			}
			current := doc.Freshness[row.ID]
			if updated := current.WithEvaluation(now, evaluation.Matched); current != updated {
				if doc.Freshness == nil {
					doc.Freshness = make(map[int64]PersonalInstructionObservation)
				}
				doc.Freshness[row.ID] = updated
				changed = true
			}
		}
	}
	if !changed {
		return false, nil
	}
	if err := writePersonalInstructions(ctx, tx, profile, doc); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// MatterFreshnessCandidates keeps active, recently touched, and scheduled
// Matters outside the bounded set whose source links need verification.
func (s *Store) MatterFreshnessCandidates(ctx context.Context, profile string, cutoff int64, limit int) ([]InboxFollowup, error) {
	rows, err := s.queryer().QueryContext(ctx, `SELECT f.id,f.revision,f.activity_ts,f.snapshot
		FROM most_inbox_followup f
		WHERE f.profile_id=? AND f.closed_ts<>0 AND f.closed_ts>0 AND f.closed_ts<=? AND f.activity_ts<=?
		  AND json_extract(f.snapshot,'$.status') IN ('done','dismissed')
		  AND (json_array_length(f.snapshot,'$.sources')>0 OR json_array_length(f.snapshot,'$.links')>0)
		  AND NOT EXISTS (SELECT 1 FROM most_followup_trigger t
		    WHERE t.followup_id=f.id AND t.enabled=1)
		  AND NOT EXISTS (SELECT 1 FROM most_followup_entry e
		    WHERE e.followup_id=f.id AND e.ts>?)
		ORDER BY f.closed_ts DESC,f.id DESC LIMIT ?`, profile, cutoff, cutoff, cutoff, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []InboxFollowup
	for rows.Next() {
		row, err := scanInboxFollowup(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}
