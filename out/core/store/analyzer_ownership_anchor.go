package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
)

type AnalyzerOwnerStatus struct {
	Binding    AnalyzerOwnerBinding
	Phase      string
	Verified   bool
	Checkpoint int64
}

type AnalyzerOwnerCheckpoint struct {
	Binding  AnalyzerOwnerBinding
	Sequence int64
}

func (s *Store) AnalyzerOwnerStatus(ctx context.Context, account string) (AnalyzerOwnerStatus, error) {
	status := AnalyzerOwnerStatus{Binding: AnalyzerOwnerBinding{AccountID: account}}
	err := s.queryer().QueryRowContext(ctx, `SELECT scope_id,local_pin,peer_pin,owner_pin,epoch,phase,verified,checkpoint_seq FROM most_analyzer_owner_scope
		WHERE account_id=?`, account).Scan(&status.Binding.ScopeID, &status.Binding.LocalPin, &status.Binding.PeerPin,
		&status.Binding.OwnerPin, &status.Binding.Epoch, &status.Phase, &status.Verified, &status.Checkpoint)
	return status, err
}

// ResetAnalyzerOwnerVerification runs before workers start. Private host anchors retain the
// managed account set even if a restored Store predates enrollment or a prior handoff.
func (s *Store) ResetAnalyzerOwnerVerification(ctx context.Context, anchors []AnalyzerOwnerCheckpoint) error {
	if len(anchors) == 0 {
		// Cached startup can read while another connection holds the write lock.
		var verified bool
		err := s.queryer().QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM most_analyzer_owner_scope WHERE verified=1)`).Scan(&verified)
		if err != nil || !verified {
			return err
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE most_analyzer_owner_scope SET verified=0 WHERE verified=1`); err != nil {
		return err
	}
	for _, checkpoint := range anchors {
		a := checkpoint.Binding
		if !a.valid() || checkpoint.Sequence < 0 {
			return ErrAnalyzerOwnershipScope
		}
		db, _, err := readAnalyzerOwner(ctx, tx, a.AccountID)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			_, err = tx.ExecContext(ctx, `INSERT INTO most_analyzer_owner_scope(account_id,scope_id,local_pin,peer_pin,owner_pin,epoch,phase,checkpoint_seq)
				VALUES(?,?,?,?,?,?,'fenced',?)`, a.AccountID, a.ScopeID, a.LocalPin, a.PeerPin, a.OwnerPin, a.Epoch, checkpoint.Sequence)
		case err == nil && db != a:
			// A missing or different checkpoint cannot be recovered by merely trusting a pin.
			_, err = tx.ExecContext(ctx, `UPDATE most_analyzer_owner_scope SET phase='fenced' WHERE account_id=?`, a.AccountID)
		}
		if err != nil {
			return err
		}
		// Same-epoch restoration can lose a consumed invocation even with a matching owner tuple.
		if _, err := tx.ExecContext(ctx, `UPDATE most_analyzer_owner_scope SET phase='fenced' WHERE account_id=? AND checkpoint_seq<?`,
			a.AccountID, checkpoint.Sequence); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ReverifyAnalyzerOwner is used after a fresh authenticated peer status response confirms the
// same account scope and epoch as both the local Store and the private host anchor.
func (s *Store) ReverifyAnalyzerOwner(ctx context.Context, a AnalyzerOwnerBinding, minimumCheckpoint int64) error {
	if !a.valid() || a.LocalPin != a.OwnerPin || minimumCheckpoint < 0 {
		return ErrAnalyzerOwnershipFence
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE most_analyzer_owner_scope SET verified=1 WHERE account_id=? AND scope_id=?
		AND local_pin=? AND peer_pin=? AND owner_pin=? AND epoch=? AND phase='active' AND checkpoint_seq>=?`,
		a.AccountID, a.ScopeID, a.LocalPin, a.PeerPin, a.OwnerPin, a.Epoch, minimumCheckpoint)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err == nil && changed != 1 {
		return ErrAnalyzerOwnershipFence
	}
	return err
}

func (s *Store) AnalyzerOwnerDispatchCheckpoints(ctx context.Context, batch AnalyzerBatch, refs []AnalyzerRef) ([]AnalyzerOwnerCheckpoint, error) {
	var expected []string
	for _, ref := range refs {
		if owner, ok := batch.owned[ref.ItemID]; ok && !slices.Contains(expected, owner.ScopeID) {
			expected = append(expected, owner.ScopeID)
		}
	}
	if len(expected) == 0 {
		return nil, nil
	}
	rows, err := s.queryer().QueryContext(ctx, `SELECT DISTINCT o.account_id,o.scope_id,o.local_pin,o.peer_pin,o.owner_pin,o.epoch,o.checkpoint_seq
		FROM most_analyzer_owner_scope o JOIN most_analyzer_owner_receipt r ON r.scope_id=o.scope_id
		WHERE r.run_id=? AND r.state='attempted' AND o.phase='active' AND o.epoch=r.epoch`, batch.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AnalyzerOwnerCheckpoint
	for rows.Next() {
		var checkpoint AnalyzerOwnerCheckpoint
		b := &checkpoint.Binding
		if err := rows.Scan(&b.AccountID, &b.ScopeID, &b.LocalPin, &b.PeerPin, &b.OwnerPin, &b.Epoch, &checkpoint.Sequence); err != nil {
			return nil, err
		}
		if !slices.Contains(expected, b.ScopeID) || checkpoint.Sequence <= 0 {
			return nil, ErrAnalyzerOwnershipFence
		}
		out = append(out, checkpoint)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) != len(expected) {
		return nil, ErrAnalyzerOwnershipFence
	}
	return out, nil
}

func (s *Store) DrainAnalyzerOwner(ctx context.Context, a AnalyzerOwnerBinding) error {
	if !a.valid() || a.LocalPin != a.OwnerPin {
		return ErrAnalyzerOwnershipFence
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE most_analyzer_owner_scope SET verified=0 WHERE account_id=? AND scope_id=?
		AND local_pin=? AND peer_pin=? AND owner_pin=? AND epoch=? AND phase='active'`,
		a.AccountID, a.ScopeID, a.LocalPin, a.PeerPin, a.OwnerPin, a.Epoch)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err == nil && changed != 1 {
		return ErrAnalyzerOwnershipFence
	}
	return err
}
