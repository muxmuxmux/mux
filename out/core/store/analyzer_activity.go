package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

const analyzerActivityLimit = 48
const analyzerActivityScope = "analyzer.activity"

type AnalyzerActivity struct {
	ID           int64
	TS           int64
	Phase        string
	Reason       string
	RunID        int64 `json:",omitempty"`
	FollowupID   int64 `json:",omitempty"`
	ModelInvoked bool
	Model        string `json:",omitempty"`
	Provider     string `json:",omitempty"`
	Refs         []AnalyzerRef
	Prompt       *AnalyzerPromptAudit   `json:",omitempty"`
	Incoming     []IncomingActivityItem `json:",omitempty"`
}

// IncomingActivityItem is the bounded, private display projection for a shared Mux AI turn.
// Tool arguments and results remain out of this projection.
type IncomingActivityItem struct {
	Kind    string `json:"kind"`
	Text    string `json:"text,omitempty"`
	Tool    string `json:"tool,omitempty"`
	IsError bool   `json:"is_error,omitempty"`
}

type AnalyzerPromptCandidate struct {
	Ref, FollowupID, Revision int64
	ExcerptRunes              int
	Ambiguous                 bool
}

// AnalyzerPromptAudit records prompt shape and selected Follow-up context, without copying source excerpts.
type AnalyzerPromptAudit struct {
	Template                 string
	ScopeGeneration          int64
	SummaryIDs               []int64
	Summaries                []InboxFollowupCandidate `json:",omitempty"`
	Omitted                  int
	TargetID, TargetRevision int64
	SummariesIncluded        bool                      `json:",omitempty"`
	Candidates               []AnalyzerPromptCandidate `json:",omitempty"`
}

func readAnalyzerActivity(ctx context.Context, q readQueryer, profile string) ([]AnalyzerActivity, error) {
	var raw string
	err := q.QueryRowContext(ctx, `SELECT value FROM most_pref WHERE scope=? AND key=?`, analyzerActivityScope, profile).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []AnalyzerActivity
	err = json.Unmarshal([]byte(raw), &entries)
	return entries, err
}

func (s *Store) AnalyzerActivity(ctx context.Context, profile string) ([]AnalyzerActivity, error) {
	return readAnalyzerActivity(ctx, s.queryer(), profile)
}

func (s *Store) AppendAnalyzerActivity(ctx context.Context, batch AnalyzerBatch, entry AnalyzerActivity) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	reader := analyzerTxStore(s, tx)
	scope, err := reader.AnalyzerScope(ctx, batch.Profile)
	if err != nil {
		return err
	}
	if scope.Generation != batch.Generation {
		if entry.Phase != "cancelled" {
			return nil
		}
		// An access change may explain the stop without exposing the former batch's sources.
		entry.Refs = nil
		entry.FollowupID = 0
		entry.Prompt = nil
		entry.Model = ""
		entry.Incoming = nil
	}
	entry.RunID = batch.ID
	if entry.Phase == "model_started" && entry.Reason == IncomingAuditKind && entry.Prompt != nil &&
		entry.Prompt.Template == IncomingAuditKind && entry.RunID > 0 &&
		len(entry.Refs) != 0 && len(entry.Refs) <= IncomingBatchInputLimit && len(entry.Refs) == len(entry.Prompt.Candidates) {
		if err := saveIncomingInputAudit(ctx, tx, batch.Profile, entry); err != nil {
			return err
		}
	}
	if err := appendAnalyzerActivity(ctx, tx, batch.Profile, entry); err != nil {
		return err
	}
	return tx.Commit()
}

func appendAnalyzerActivity(ctx context.Context, tx *sql.Tx, profile string, entries ...AnalyzerActivity) error {
	if len(entries) == 0 {
		return nil
	}
	existing, err := readAnalyzerActivity(ctx, tx, profile)
	if err != nil {
		return err
	}
	var seq int64
	if len(existing) > 0 {
		seq = existing[len(existing)-1].ID
	}
	for _, entry := range entries {
		seq++
		entry.ID = seq
		existing = append(existing, entry)
	}
	if len(existing) > analyzerActivityLimit {
		existing = existing[len(existing)-analyzerActivityLimit:]
	}
	raw, err := json.Marshal(existing)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO most_pref(scope,key,value,updated_ts) VALUES (?,?,?,?)
		ON CONFLICT(scope,key) DO UPDATE SET value=excluded.value,updated_ts=excluded.updated_ts`,
		analyzerActivityScope, profile, string(raw), entries[len(entries)-1].TS)
	return err
}

type AnalyzerQueueState struct {
	NextWindowTS int64
	Refs         []AnalyzerRef
}

func (s *Store) AnalyzerQueue(ctx context.Context, profile string) (AnalyzerQueueState, error) {
	var q AnalyzerQueueState
	next, err := analyzerNextWindow(ctx, s.queryer(), profile, false, false)
	if err != nil || next == 0 {
		return q, err
	}
	q.NextWindowTS = next
	rows, err := s.queryer().QueryContext(ctx, `SELECT item_id,conversation_id,fingerprint FROM most_analyzer_ref
		WHERE profile_id=? AND pending=1 ORDER BY first_ts,item_id LIMIT ?`, profile, AnalyzerBatchLimit)
	if err != nil {
		return q, err
	}
	defer rows.Close()
	for rows.Next() {
		var r AnalyzerRef
		if err := rows.Scan(&r.ItemID, &r.ConversationID, &r.Fingerprint); err != nil {
			return q, err
		}
		q.Refs = append(q.Refs, r)
	}
	return q, rows.Err()
}
