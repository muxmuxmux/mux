package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
)

const IncomingAuditKind = "incoming_muxai"
const incomingInputAuditLimit = 128

func incomingInputAuditScope(profile string) string { return "muxai.incoming.audit:" + profile }

// IncomingInputAudit remembers ref order and exact original revision without copying private text.
type IncomingInputAudit struct {
	Refs       []AnalyzerRef
	Candidates []AnalyzerPromptCandidate
}

func saveIncomingInputAudit(ctx context.Context, tx *sql.Tx, profile string, entry AnalyzerActivity) error {
	raw, err := json.Marshal(IncomingInputAudit{Refs: entry.Refs, Candidates: entry.Prompt.Candidates})
	if err != nil {
		return err
	}
	scope := incomingInputAuditScope(profile)
	if _, err := tx.ExecContext(ctx, `INSERT INTO most_pref(scope,key,value,updated_ts) VALUES (?,?,?,?)
		ON CONFLICT(scope,key) DO NOTHING`, scope, strconv.FormatInt(entry.RunID, 10), string(raw), entry.TS); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM most_pref WHERE scope=? AND key IN (
		SELECT key FROM most_pref WHERE scope=? ORDER BY CAST(key AS INTEGER) DESC LIMIT -1 OFFSET ?)`,
		scope, scope, incomingInputAuditLimit)
	return err
}

func (s *Store) IncomingInputAudit(ctx context.Context, profile string, id int64) (*IncomingInputAudit, error) {
	var raw string
	err := s.queryer().QueryRowContext(ctx, `SELECT value FROM most_pref WHERE scope=? AND key=?`,
		incomingInputAuditScope(profile), strconv.FormatInt(id, 10)).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var audit IncomingInputAudit
	if err := json.Unmarshal([]byte(raw), &audit); err != nil {
		return nil, err
	}
	return &audit, nil
}
