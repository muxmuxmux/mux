package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// InboxFollowupEntryLinkLimit covers all 32 chat/message sources and 16 other links
// allowed on one Follow-up, so a reply can retain the entire evidence scope.
const InboxFollowupEntryLinkLimit = 48

type InboxFollowupCandidate struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
}

type InboxFollowupLink struct {
	Kind           string `json:"kind"`
	ID             int64  `json:"id"`
	ConversationID int64  `json:"conversation_id,omitempty"`
	Anchor         string `json:"anchor,omitempty"`
}

type InboxFollowupAvatar struct {
	Kind  string             `json:"kind"`
	Value string             `json:"value,omitempty"`
	Link  *InboxFollowupLink `json:"link,omitempty"`
}

type InboxFollowupEntry struct {
	Revision   int64               `json:"revision"`
	Sequence   int64               `json:"sequence"`
	TS         int64               `json:"ts"`
	Kind       string              `json:"kind"`
	Operation  string              `json:"-"`
	Text       string              `json:"text,omitempty"`
	Reason     string              `json:"reason,omitempty"`
	Result     string              `json:"result,omitempty"`
	Status     string              `json:"status,omitempty"`
	ApprovalID string              `json:"approval_id,omitempty"`
	Links      []InboxFollowupLink `json:"-"`
}

const followupProfileSQL = `COALESCE(NULLIF(
 (SELECT value FROM most_pref WHERE scope='' AND key='profile.active'),''),'global')`

func appendInboxFollowupEntry(ctx context.Context, tx *sql.Tx, id int64, e InboxFollowupEntry) error {
	raw, err := json.Marshal(e.Links)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO most_followup_entry
 (followup_id,revision,ts,kind,operation,text,reason,result,status,approval_id,sources)
 VALUES (?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(followup_id,operation) DO NOTHING`,
		id, e.Revision, e.TS, e.Kind, e.Operation, e.Text, e.Reason, e.Result, e.Status, e.ApprovalID, string(raw))
	return err
}

func validateInboxFollowupEntry(e InboxFollowupEntry) error {
	if e.Operation == "" || strings.HasPrefix(e.Operation, "revision:") || len(e.Operation) > 256 || e.Revision < 1 || e.TS < 1 || len(e.Links) > InboxFollowupEntryLinkLimit ||
		len(e.Text) > 16000 || len(e.Reason) > 2000 || len(e.Result) > 8000 || len(e.Status) > 80 || len(e.ApprovalID) > 256 {
		return errors.New("invalid follow-up timeline entry")
	}
	switch e.Kind {
	case "user", "assistant", "trigger", "tool", "update", "outcome":
	default:
		return errors.New("invalid follow-up timeline kind")
	}
	return nil
}

// AppendInboxFollowupTimeline appends an immutable event to the exact captured revision.
func (s *Store) AppendInboxFollowupTimeline(ctx context.Context, profile string, id int64, e InboxFollowupEntry) (int64, error) {
	if err := validateInboxFollowupEntry(e); err != nil {
		return 0, err
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var revision int64
	err = tx.QueryRowContext(ctx, `SELECT revision FROM most_inbox_followup WHERE profile_id=? AND id=? AND profile_id=`+followupProfileSQL, profile, id).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrInboxFollowupMissing
	}
	if err != nil {
		return 0, err
	}
	var seq int64
	raw, err := json.Marshal(e.Links)
	if err != nil {
		return 0, err
	}
	var same bool
	err = tx.QueryRowContext(ctx, `SELECT sequence,revision=? AND kind=? AND text=? AND reason=? AND result=? AND status=? AND approval_id=? AND sources=?
 FROM most_followup_entry WHERE followup_id=? AND operation=?`,
		e.Revision, e.Kind, e.Text, e.Reason, e.Result, e.Status, e.ApprovalID, string(raw), id, e.Operation).Scan(&seq, &same)
	if err == nil {
		if !same {
			return 0, ErrInboxFollowupRevision
		}
		return seq, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if revision != e.Revision {
		return 0, ErrInboxFollowupRevision
	}
	if err = appendInboxFollowupEntry(ctx, tx, id, e); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE most_inbox_followup SET activity_ts=max(activity_ts,?) WHERE id=?`, e.TS, id); err != nil {
		return 0, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT sequence FROM most_followup_entry WHERE followup_id=? AND operation=?`, id, e.Operation).Scan(&seq); err != nil {
		return 0, err
	}
	return seq, tx.Commit()
}

func (s *Store) InboxFollowupTimeline(ctx context.Context, profile string, id, revision int64, limit int) (int64, []InboxFollowupEntry, error) {
	var cursor int64
	err := s.queryer().QueryRowContext(ctx, `SELECT read_through FROM most_inbox_followup WHERE profile_id=? AND id=?`, profile, id).Scan(&cursor)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, ErrInboxFollowupMissing
	}
	if err != nil {
		return 0, nil, err
	}
	rows, err := s.queryer().QueryContext(ctx, `SELECT e.sequence,e.revision,e.ts,e.kind,e.text,e.reason,e.result,e.status,e.approval_id,e.sources
 FROM most_followup_entry e JOIN most_inbox_followup f ON f.id=e.followup_id
 WHERE f.profile_id=? AND f.id=? AND e.revision<=? ORDER BY e.sequence DESC LIMIT ?`, profile, id, revision, limit)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	entries := make([]InboxFollowupEntry, 0)
	for rows.Next() {
		var e InboxFollowupEntry
		var raw string
		if err = rows.Scan(&e.Sequence, &e.Revision, &e.TS, &e.Kind, &e.Text, &e.Reason, &e.Result, &e.Status, &e.ApprovalID, &raw); err != nil {
			return 0, nil, err
		}
		if err = json.Unmarshal([]byte(raw), &e.Links); err != nil {
			return 0, nil, err
		}
		entries = append(entries, e)
	}
	return cursor, entries, rows.Err()
}

func (s *Store) MarkInboxFollowupRead(ctx context.Context, profile string, id, through int64) error {
	changed, err := s.DB.ExecContext(ctx, `UPDATE most_inbox_followup SET read_through=max(read_through,?)
 WHERE profile_id=? AND id=? AND profile_id=`+followupProfileSQL+` AND EXISTS (
 SELECT 1 FROM most_followup_entry WHERE followup_id=? AND sequence=?)`, through, profile, id, id, through)
	if err != nil {
		return err
	}
	n, err := changed.RowsAffected()
	if err == nil && n != 1 {
		return ErrInboxFollowupMissing
	}
	return err
}
