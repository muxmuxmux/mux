package store

import (
	"context"
	"database/sql"
	"errors"
)

type InboxFollowupRun struct {
	ID, FollowupID, FollowupRevision, TriggerID, TriggerRevision int64
	SourceItemID, SourceConversationID, OccurrenceTS, LeaseUntil int64
	Profile, SourceKey, SourceFingerprint, State, ClaimToken     string
}

func (s *Store) EnqueueInboxFollowupRun(ctx context.Context, r InboxFollowupRun) (bool, error) {
	if r.SourceKey == "" || len(r.SourceKey) > 512 || len(r.SourceFingerprint) > 256 || r.OccurrenceTS <= 0 {
		return false, errors.New("invalid follow-up trigger occurrence")
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO most_followup_run(followup_id,followup_revision,trigger_id,trigger_revision,source_key,
 source_item_id,source_conversation_id,source_fingerprint,occurrence_ts,state)
 SELECT f.id,f.revision,t.id,t.revision,?,?,?,?,?,'pending' FROM most_inbox_followup f
 JOIN most_followup_trigger t ON t.followup_id=f.id WHERE f.profile_id=? AND f.profile_id=`+followupProfileSQL+`
 AND f.id=? AND f.revision=? AND f.closed_ts=0 AND t.id=? AND t.revision=? AND t.enabled=1
 ON CONFLICT(trigger_id,trigger_revision,source_key) DO NOTHING`,
		r.SourceKey, r.SourceItemID, r.SourceConversationID, r.SourceFingerprint, r.OccurrenceTS, r.Profile,
		r.FollowupID, r.FollowupRevision, r.TriggerID, r.TriggerRevision)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (s *Store) ClaimInboxFollowupRuns(ctx context.Context, profile, token string, now, leaseUntil int64, limit int) ([]InboxFollowupRun, error) {
	if token == "" || len(token) > 256 || leaseUntil <= now {
		return nil, errors.New("invalid follow-up trigger lease")
	}
	// Stale work is retired inside the same transaction. Expired claims are eligible again.
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE most_followup_run AS r SET state='terminal',claim_token='',lease_until=0
 WHERE r.state<>'terminal' AND EXISTS(SELECT 1 FROM most_inbox_followup f
 WHERE f.id=r.followup_id AND f.profile_id=? AND f.profile_id=`+followupProfileSQL+`
 AND (f.revision<>r.followup_revision OR f.closed_ts<>0 OR NOT EXISTS(SELECT 1 FROM most_followup_trigger t
 WHERE t.id=r.trigger_id AND t.followup_id=f.id AND t.revision=r.trigger_revision AND t.enabled=1)))`, profile); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `UPDATE most_followup_run SET state='claimed',claim_token=?,lease_until=? WHERE id IN (
 SELECT r.id FROM most_followup_run r JOIN most_inbox_followup f ON f.id=r.followup_id
 WHERE f.profile_id=? AND f.profile_id=`+followupProfileSQL+`
 AND (r.state='pending' OR (r.state='claimed' AND r.lease_until<=?))`+analyzerRunnableTriggers+` ORDER BY r.id LIMIT ?)
 RETURNING id,followup_id,followup_revision,trigger_id,trigger_revision,source_key,source_item_id,source_conversation_id,source_fingerprint,occurrence_ts`,
		token, leaseUntil, profile, now, now, max(1, min(limit, 64)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	runs := make([]InboxFollowupRun, 0)
	for rows.Next() {
		r := InboxFollowupRun{Profile: profile, State: "claimed", ClaimToken: token, LeaseUntil: leaseUntil}
		if err := rows.Scan(&r.ID, &r.FollowupID, &r.FollowupRevision, &r.TriggerID, &r.TriggerRevision, &r.SourceKey,
			&r.SourceItemID, &r.SourceConversationID, &r.SourceFingerprint, &r.OccurrenceTS); err != nil {
			return nil, err
		}
		runs = append(runs, r)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	return runs, tx.Commit()
}

func (s *Store) FinishInboxFollowupRun(ctx context.Context, profile string, id int64, token, status string, now int64) (bool, error) {
	if token == "" || status != "terminal" && status != "pending" {
		return false, errors.New("invalid follow-up trigger checkpoint")
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE most_followup_run SET state=?,claim_token='',lease_until=0 WHERE id=? AND state='claimed' AND claim_token=?
 AND lease_until>? AND followup_id IN(SELECT id FROM most_inbox_followup WHERE profile_id=?)`, status, id, token, now, profile)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// CompleteInboxFollowupRun records a terminal event and acknowledges the lease in the same transaction.
func (s *Store) CompleteInboxFollowupRun(ctx context.Context, profile string, id int64, token string, now int64, e InboxFollowupEntry) (int64, error) {
	return s.completeInboxFollowupRun(ctx, profile, id, token, now, e, nil, nil)
}

func (s *Store) CompleteAnalyzerInboxFollowupRun(ctx context.Context, batch AnalyzerBatch, id int64, token string, now int64, e InboxFollowupEntry, check func(*Store) error) (int64, error) {
	return s.completeInboxFollowupRun(ctx, batch.Profile, id, token, now, e, &batch, check)
}

func (s *Store) completeInboxFollowupRun(ctx context.Context, profile string, id int64, token string, now int64, e InboxFollowupEntry, batch *AnalyzerBatch, check func(*Store) error) (int64, error) {
	if token == "" {
		return 0, errors.New("invalid follow-up trigger lease")
	}
	if err := validateInboxFollowupEntry(e); err != nil {
		return 0, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if batch != nil {
		reader := analyzerTxStore(s, tx)
		scope, err := reader.activeAnalyzerScope(ctx, profile)
		if err != nil {
			return 0, err
		}
		if !scope.Enabled || scope.Generation != batch.Generation {
			return 0, ErrAnalyzerScopeChanged
		}
		if check != nil {
			if err := check(reader); err != nil {
				return 0, err
			}
		}
		if _, err := verifyAnalyzerOwnedSources(ctx, tx, *batch, batch.Refs); err != nil {
			return 0, err
		}
	}
	var followupID int64
	err = tx.QueryRowContext(ctx, `UPDATE most_followup_run AS r SET state='terminal',claim_token='',lease_until=0
 WHERE r.id=? AND r.state='claimed' AND r.claim_token=? AND r.lease_until>? AND r.followup_revision=?
 AND EXISTS(SELECT 1 FROM most_inbox_followup f JOIN most_followup_trigger t ON t.followup_id=f.id
 WHERE f.id=r.followup_id AND f.revision=r.followup_revision AND f.profile_id=? AND f.profile_id=`+followupProfileSQL+`
 AND f.closed_ts=0 AND t.id=r.trigger_id AND t.revision=r.trigger_revision AND t.enabled=1)
 RETURNING followup_id`, id, token, now, e.Revision, profile).Scan(&followupID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrInboxFollowupRevision
	}
	if err != nil {
		return 0, err
	}
	if err = appendInboxFollowupEntry(ctx, tx, followupID, e); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE most_inbox_followup SET activity_ts=max(activity_ts,?) WHERE id=?`, e.TS, followupID); err != nil {
		return 0, err
	}
	var seq int64
	if err = tx.QueryRowContext(ctx, `SELECT sequence FROM most_followup_entry WHERE followup_id=? AND operation=?`, followupID, e.Operation).Scan(&seq); err != nil {
		return 0, err
	}
	if batch != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE most_analyzer_owner_receipt SET state='processed' WHERE run_id=? AND state='attempted'`, batch.ID); err != nil {
			return 0, err
		}
	}
	return seq, tx.Commit()
}
