package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"
)

const analyzerOwnerReceiptLimit = 4096

type AnalyzerOwnerReceipt struct {
	Source string `json:"source"`
	Work   string `json:"work"`
	State  string `json:"state"`
	Epoch  int64  `json:"epoch"`
}

type AnalyzerOwnerHandoff struct {
	Scope       string                 `json:"scope"`
	From        string                 `json:"from"`
	To          string                 `json:"to"`
	Epoch       int64                  `json:"epoch"`
	Receipts    []AnalyzerOwnerReceipt `json:"receipts"`
	Pending     []AnalyzerOwnerPending `json:"pending"`
	BudgetDay   string                 `json:"budget_day"`
	BudgetUsed  int                    `json:"budget_used"`
	ResumeAfter int64                  `json:"resume_after"`
	Checkpoint  int64                  `json:"checkpoint_seq"`
	Cutover     int64                  `json:"cutover_ts"`
}

type AnalyzerOwnerPending struct {
	Source string `json:"source"`
	First  int64  `json:"first"`
	Last   int64  `json:"last"`
}

func (h AnalyzerOwnerHandoff) valid() bool {
	if !deviceSyncHex(h.Scope, 64) || !deviceSyncHex(h.From, 64) || !deviceSyncHex(h.To, 64) ||
		h.From == h.To || h.Epoch < 2 || h.Receipts == nil || h.Pending == nil || len(h.Receipts)+len(h.Pending) > analyzerOwnerReceiptLimit {
		return false
	}
	if h.ResumeAfter < 0 || h.ResumeAfter > 253402300799999 || h.BudgetUsed < 0 || h.BudgetUsed > 8 ||
		h.Checkpoint < 0 || h.Cutover <= 0 || h.Cutover > 253402300799999 {
		return false
	}
	if h.BudgetDay == "" {
		if h.BudgetUsed != 0 {
			return false
		}
	} else if day, err := time.Parse(time.DateOnly, h.BudgetDay); err != nil || day.Format(time.DateOnly) != h.BudgetDay || h.BudgetUsed == 0 {
		return false
	}
	var previous string
	for _, p := range h.Pending {
		if !deviceSyncHex(p.Source, 64) || p.First <= 0 || p.Last < p.First || p.Source <= previous {
			return false
		}
		previous = p.Source
	}
	previous = ""
	for _, r := range h.Receipts {
		key := r.Source + r.Work
		if !deviceSyncHex(r.Source, 64) || r.Work != "arrival" && r.Work != "arrival_trigger" ||
			r.State != "processed" && r.State != "uncertain" || r.Epoch < 1 || r.Epoch >= h.Epoch || key <= previous {
			return false
		}
		previous = key
	}
	return true
}

// FenceAnalyzerOwner persists the checkpoint and disables admissions before the owner can send
// it to the successor. It can read the same checkpoint after a crash or lost reply.
func (s *Store) FenceAnalyzerOwner(ctx context.Context, account, device, next string) (AnalyzerOwnerHandoff, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return AnalyzerOwnerHandoff{}, err
	}
	defer tx.Rollback()
	b, phase, err := readAnalyzerOwner(ctx, tx, account)
	if err != nil {
		return AnalyzerOwnerHandoff{}, err
	}
	if !b.valid() || b.LocalPin != device || b.PeerPin != next {
		return AnalyzerOwnerHandoff{}, ErrAnalyzerOwnershipFence
	}
	if phase == "fenced" && b.OwnerPin == next {
		return savedAnalyzerOwnerHandoff(ctx, tx, b.ScopeID, b.Epoch)
	}
	if phase != "active" || b.OwnerPin != device {
		return AnalyzerOwnerHandoff{}, ErrAnalyzerOwnershipFence
	}
	if _, err := tx.ExecContext(ctx, `UPDATE most_analyzer_owner_receipt SET state='uncertain' WHERE scope_id=? AND state='attempted'`, b.ScopeID); err != nil {
		return AnalyzerOwnerHandoff{}, err
	}
	h := AnalyzerOwnerHandoff{Scope: b.ScopeID, From: device, To: next, Epoch: b.Epoch + 1,
		Receipts: []AnalyzerOwnerReceipt{}, Pending: []AnalyzerOwnerPending{}}
	if err := tx.QueryRowContext(ctx, `SELECT budget_day,budget_used,resume_after,checkpoint_seq,cutover_ts FROM most_analyzer_owner_scope WHERE scope_id=?`, b.ScopeID).
		Scan(&h.BudgetDay, &h.BudgetUsed, &h.ResumeAfter, &h.Checkpoint, &h.Cutover); err != nil {
		return AnalyzerOwnerHandoff{}, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT source_key,workload,state,epoch FROM most_analyzer_owner_receipt
		WHERE scope_id=? ORDER BY source_key,workload LIMIT ?`, b.ScopeID, analyzerOwnerReceiptLimit+1)
	if err != nil {
		return AnalyzerOwnerHandoff{}, err
	}
	for rows.Next() {
		var receipt AnalyzerOwnerReceipt
		if err := rows.Scan(&receipt.Source, &receipt.Work, &receipt.State, &receipt.Epoch); err != nil {
			rows.Close()
			return AnalyzerOwnerHandoff{}, err
		}
		h.Receipts = append(h.Receipts, receipt)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return AnalyzerOwnerHandoff{}, err
	}
	if err := readAnalyzerOwnerPending(ctx, tx, &h); err != nil {
		return AnalyzerOwnerHandoff{}, err
	}
	if !h.valid() {
		return AnalyzerOwnerHandoff{}, ErrAnalyzerOwnershipFence
	}
	if _, err := tx.ExecContext(ctx, `UPDATE most_analyzer_owner_scope SET owner_pin=?,epoch=?,phase='fenced',verified=0 WHERE account_id=?`, next, h.Epoch, account); err != nil {
		return AnalyzerOwnerHandoff{}, err
	}
	if err := saveAnalyzerOwnerHandoff(ctx, tx, h); err != nil {
		return AnalyzerOwnerHandoff{}, err
	}
	return h, tx.Commit()
}

func readAnalyzerOwnerPending(ctx context.Context, tx *sql.Tx, h *AnalyzerOwnerHandoff) error {
	rows, err := tx.QueryContext(ctx, `WITH pending(source_key,first_ts,last_ts) AS (
		SELECT p.source_key,r.first_ts,r.last_ts FROM most_analyzer_owner_source p
		JOIN most_item i ON i.id=p.item_id AND i.ts>=?
		JOIN most_analyzer_ref r ON r.item_id=p.item_id AND r.fingerprint=p.fingerprint WHERE p.scope_id=? AND r.profile_id=? AND r.pending=1
		UNION ALL SELECT source_key,first_ts,last_ts FROM most_analyzer_owner_waiting WHERE scope_id=?
	) SELECT p.source_key,min(p.first_ts),max(p.last_ts) FROM pending p WHERE NOT EXISTS (
		SELECT 1 FROM most_analyzer_owner_receipt a WHERE a.scope_id=? AND a.source_key=p.source_key AND a.workload='arrival'
	) GROUP BY p.source_key ORDER BY p.source_key LIMIT ?`, h.Cutover, h.Scope, GlobalProfile, h.Scope, h.Scope, analyzerOwnerReceiptLimit+1)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var pending AnalyzerOwnerPending
		if err := rows.Scan(&pending.Source, &pending.First, &pending.Last); err != nil {
			return err
		}
		h.Pending = append(h.Pending, pending)
	}
	return rows.Err()
}

func savedAnalyzerOwnerHandoff(ctx context.Context, q readQueryer, scope string, epoch int64) (AnalyzerOwnerHandoff, error) {
	var saved string
	var h AnalyzerOwnerHandoff
	err := q.QueryRowContext(ctx, `SELECT checkpoint FROM most_analyzer_owner_handoff WHERE scope_id=? AND epoch=?`, scope, epoch).Scan(&saved)
	if err != nil {
		return h, err
	}
	err = json.Unmarshal([]byte(saved), &h)
	return h, err
}

func saveAnalyzerOwnerHandoff(ctx context.Context, tx *sql.Tx, h AnalyzerOwnerHandoff) error {
	data, err := json.Marshal(h)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO most_analyzer_owner_handoff(scope_id,epoch,checkpoint) VALUES(?,?,?)`, h.Scope, h.Epoch, string(data))
	return err
}

// InstallAnalyzerHandoff requires verified transport proof from the current owner and an exact
// local pending scope. The successor admits work only after the checkpoint and epoch commit.
func (s *Store) InstallAnalyzerHandoff(ctx context.Context, account, authenticatedPeer string, h AnalyzerOwnerHandoff) error {
	if !h.valid() || authenticatedPeer != h.From {
		return ErrAnalyzerOwnershipFence
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	b, phase, err := readAnalyzerOwner(ctx, tx, account)
	if err != nil {
		return err
	}
	if b.ScopeID != h.Scope || b.LocalPin != h.To || b.PeerPin != h.From {
		return ErrAnalyzerOwnershipFence
	}
	if phase == "active" && b.OwnerPin == b.LocalPin && b.Epoch == h.Epoch {
		old, err := savedAnalyzerOwnerHandoff(ctx, tx, h.Scope, h.Epoch)
		if err != nil {
			return err
		}
		if old.Scope == h.Scope && old.From == h.From && old.To == h.To && old.Epoch == h.Epoch &&
			old.BudgetDay == h.BudgetDay && old.BudgetUsed == h.BudgetUsed && old.ResumeAfter == h.ResumeAfter &&
			old.Checkpoint == h.Checkpoint && old.Cutover == h.Cutover &&
			slices.Equal(old.Receipts, h.Receipts) && slices.Equal(old.Pending, h.Pending) {
			return nil
		}
		return ErrAnalyzerOwnershipFence
	}
	if (phase != "staged" && phase != "fenced") || b.OwnerPin != authenticatedPeer || b.Epoch+1 != h.Epoch {
		return ErrAnalyzerOwnershipFence
	}
	var previousCheckpoint int64
	if err := tx.QueryRowContext(ctx, `SELECT checkpoint_seq FROM most_analyzer_owner_scope WHERE scope_id=?`, b.ScopeID).
		Scan(&previousCheckpoint); err != nil {
		return err
	}
	if previousCheckpoint > h.Checkpoint {
		return ErrAnalyzerOwnershipFence
	}
	for _, receipt := range h.Receipts {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO most_analyzer_owner_receipt(scope_id,source_key,workload,state,epoch) VALUES(?,?,?,?,?)`,
			h.Scope, receipt.Source, receipt.Work, receipt.State, receipt.Epoch); err != nil {
			return err
		}
		var same bool
		if err := tx.QueryRowContext(ctx, `SELECT state=? AND epoch=? FROM most_analyzer_owner_receipt WHERE scope_id=? AND source_key=? AND workload=?`,
			receipt.State, receipt.Epoch, h.Scope, receipt.Source, receipt.Work).Scan(&same); err != nil {
			return err
		}
		if !same {
			return ErrAnalyzerOwnershipFence
		}
	}
	for _, pending := range h.Pending {
		if _, err := tx.ExecContext(ctx, `INSERT INTO most_analyzer_owner_waiting(scope_id,source_key,first_ts,last_ts) VALUES(?,?,?,?)
		ON CONFLICT(scope_id,source_key) DO UPDATE SET first_ts=min(first_ts,excluded.first_ts),last_ts=max(last_ts,excluded.last_ts)`,
			h.Scope, pending.Source, pending.First, pending.Last); err != nil {
			return err
		}
	}
	if err := mergeAnalyzerOwnerPending(ctx, tx, h.Scope); err != nil {
		return err
	}
	if err := saveAnalyzerOwnerHandoff(ctx, tx, h); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE most_analyzer_owner_scope SET owner_pin=?,epoch=?,phase='active',verified=1,
		budget_used=CASE WHEN budget_day=? THEN max(budget_used,?) WHEN budget_day<? THEN ? ELSE budget_used END,
		budget_day=max(budget_day,?),resume_after=max(resume_after,?),checkpoint_seq=?,cutover_ts=max(cutover_ts,?) WHERE account_id=?`,
		h.To, h.Epoch, h.BudgetDay, h.BudgetUsed, h.BudgetDay, h.BudgetUsed, h.BudgetDay, h.ResumeAfter, h.Checkpoint, h.Cutover, account); err != nil {
		return err
	}
	return tx.Commit()
}

func mergeAnalyzerOwnerPending(ctx context.Context, tx *sql.Tx, scope string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE most_analyzer_ref AS r SET
		first_ts=min(first_ts,(SELECT w.first_ts FROM most_analyzer_owner_waiting w WHERE w.scope_id=? AND w.source_key=p.source_key)),
		last_ts=max(last_ts,(SELECT w.last_ts FROM most_analyzer_owner_waiting w WHERE w.scope_id=? AND w.source_key=p.source_key))
		FROM most_analyzer_owner_source p WHERE p.scope_id=? AND p.item_id=r.item_id AND p.fingerprint=r.fingerprint AND r.profile_id=? AND r.pending=1
		AND EXISTS(SELECT 1 FROM most_analyzer_owner_waiting w WHERE w.scope_id=p.scope_id AND w.source_key=p.source_key)`, scope, scope, scope, GlobalProfile); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM most_analyzer_owner_waiting AS w WHERE scope_id=? AND (
		EXISTS(SELECT 1 FROM most_analyzer_owner_source p JOIN most_analyzer_ref r ON r.item_id=p.item_id AND r.fingerprint=p.fingerprint
			WHERE p.scope_id=w.scope_id AND p.source_key=w.source_key AND r.profile_id=?) OR
		EXISTS(SELECT 1 FROM most_analyzer_owner_receipt a WHERE a.scope_id=w.scope_id AND a.source_key=w.source_key AND a.workload='arrival'))`, scope, GlobalProfile)
	return err
}
