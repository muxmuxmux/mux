package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type InboxFollowupPattern struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type InboxFollowupTrigger struct {
	ID                 int64                 `json:"id"`
	FollowupID         int64                 `json:"-"`
	Revision           int64                 `json:"revision"`
	Profile            string                `json:"-"`
	Enabled            bool                  `json:"enabled"`
	Kind               string                `json:"kind"`
	AccountID          string                `json:"account_id,omitempty"`
	ConversationID     int64                 `json:"conversation_id,omitempty"`
	CalendarEventID    int64                 `json:"calendar_event_id,omitempty"`
	StartsAt           int64                 `json:"starts_at,omitempty"`
	ExpiresAt          int64                 `json:"expires_at,omitempty"`
	AlarmAt            int64                 `json:"alarm_at,omitempty"`
	From               *InboxFollowupPattern `json:"from,omitempty"`
	To                 *InboxFollowupPattern `json:"to,omitempty"`
	CC                 *InboxFollowupPattern `json:"cc,omitempty"`
	Subject            *InboxFollowupPattern `json:"subject,omitempty"`
	Body               *InboxFollowupPattern `json:"body,omitempty"`
	ConversationNative string                `json:"-"`
	CalendarAnchor     string                `json:"-"`
}

type inboxFollowupTriggerRecord struct {
	InboxFollowupTrigger
	ConversationNative string `json:"conversation_native,omitempty"`
	CalendarAnchor     string `json:"calendar_anchor,omitempty"`
}

func (s *Store) inboxFollowupTriggerQuery(ctx context.Context, profile, where string, args ...any) ([]InboxFollowupTrigger, error) {
	rows, err := s.queryer().QueryContext(ctx, `SELECT t.id,t.followup_id,t.revision,t.config
 FROM most_followup_trigger t JOIN most_inbox_followup f ON f.id=t.followup_id WHERE f.profile_id=? AND `+where, append([]any{profile}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]InboxFollowupTrigger, 0)
	for rows.Next() {
		var id, fid, rev int64
		var raw string
		if err := rows.Scan(&id, &fid, &rev, &raw); err != nil {
			return nil, err
		}
		var r inboxFollowupTriggerRecord
		if err := json.Unmarshal([]byte(raw), &r); err != nil {
			return nil, err
		}
		t := r.InboxFollowupTrigger
		t.ID, t.FollowupID, t.Revision, t.Profile = id, fid, rev, profile
		t.ConversationNative, t.CalendarAnchor = r.ConversationNative, r.CalendarAnchor
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) InboxFollowupTriggers(ctx context.Context, profile string, followupID int64) ([]InboxFollowupTrigger, error) {
	return s.inboxFollowupTriggerQuery(ctx, profile, "f.id=? ORDER BY t.id", followupID)
}
func (s *Store) InboxFollowupTrigger(ctx context.Context, profile string, followupID, triggerID int64) (InboxFollowupTrigger, error) {
	out, err := s.inboxFollowupTriggerQuery(ctx, profile, "f.id=? AND t.id=?", followupID, triggerID)
	if err != nil {
		return InboxFollowupTrigger{}, err
	}
	if len(out) != 1 {
		return InboxFollowupTrigger{}, ErrInboxFollowupMissing
	}
	return out[0], nil
}
func (s *Store) InboxFollowupArrivalTriggers(ctx context.Context, profile, account string, conversationID int64, limit int) ([]InboxFollowupTrigger, error) {
	return s.inboxFollowupTriggerQuery(ctx, profile, `f.closed_ts=0 AND t.enabled=1 AND t.kind='arrival'
 AND t.account_id IN ('',?) AND t.conversation_id IN (0,?) ORDER BY t.id LIMIT ?`, account, conversationID, max(1, min(limit, 256)))
}
func (s *Store) InboxFollowupDueTriggers(ctx context.Context, profile string, now int64, limit int) ([]InboxFollowupTrigger, error) {
	return s.inboxFollowupTriggerQuery(ctx, profile, `f.closed_ts=0 AND t.enabled=1 AND t.kind='alarm'
 AND t.alarm_at>0 AND t.alarm_at<=?
 AND COALESCE(json_extract(t.config,'$.starts_at'),0)<=t.alarm_at
 AND (COALESCE(json_extract(t.config,'$.expires_at'),0)=0 OR json_extract(t.config,'$.expires_at')>?)
 AND NOT EXISTS(SELECT 1 FROM most_followup_run r WHERE r.trigger_id=t.id AND r.trigger_revision=t.revision)
 ORDER BY t.alarm_at,t.id LIMIT ?`, now, now, max(1, min(limit, 256)))
}

func (s *Store) SaveInboxFollowupTrigger(ctx context.Context, profile string, followupID, expected, ts int64, t InboxFollowupTrigger, remove bool) (InboxFollowupTrigger, error) {
	return s.saveInboxFollowupTrigger(ctx, profile, followupID, expected, ts, t, remove, nil)
}

func (s *Store) AcceptAnalyzerFollowupTrigger(ctx context.Context, profile string, followupID, expected, ts int64, t InboxFollowupTrigger, a AnalyzerTriggerAcceptance) (InboxFollowupTrigger, error) {
	return s.saveInboxFollowupTrigger(ctx, profile, followupID, expected, ts, t, false, &a)
}

func (s *Store) saveInboxFollowupTrigger(ctx context.Context, profile string, followupID, expected, ts int64, t InboxFollowupTrigger, remove bool, a *AnalyzerTriggerAcceptance) (InboxFollowupTrigger, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return t, err
	}
	defer tx.Rollback()
	f, err := scanInboxFollowup(tx.QueryRowContext(ctx, `SELECT id,revision,activity_ts,snapshot FROM most_inbox_followup
 WHERE profile_id=? AND id=? AND profile_id=`+followupProfileSQL, profile, followupID))
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrInboxFollowupMissing
	}
	if err != nil {
		return t, err
	}
	if f.Revision != expected {
		return t, ErrInboxFollowupRevision
	}
	if a != nil {
		if err := a.check(ctx, tx, f); err != nil {
			return t, err
		}
	}
	raw, err := json.Marshal(inboxFollowupTriggerRecord{t, t.ConversationNative, t.CalendarAnchor})
	if err != nil {
		return t, err
	}
	var changed sql.Result
	label := "Updated trigger"
	switch {
	case remove:
		label = "Removed trigger"
		changed, err = tx.ExecContext(ctx, `DELETE FROM most_followup_trigger WHERE id=? AND followup_id=?`, t.ID, followupID)
	case t.ID == 0:
		label = "Added trigger"
		changed, err = tx.ExecContext(ctx, `INSERT INTO most_followup_trigger(followup_id,revision,enabled,kind,account_id,conversation_id,alarm_at,config)
  SELECT ?,1,?,?,?,?,?,? WHERE (SELECT count(*) FROM most_followup_trigger WHERE followup_id=?)<32`,
			followupID, t.Enabled, t.Kind, t.AccountID, t.ConversationID, t.AlarmAt, string(raw), followupID)
		if err == nil {
			t.ID, err = changed.LastInsertId()
		}
	case t.ID > 0:
		changed, err = tx.ExecContext(ctx, `UPDATE most_followup_trigger SET revision=revision+1,enabled=?,kind=?,account_id=?,conversation_id=?,alarm_at=?,config=?
  WHERE id=? AND followup_id=? AND revision=?`, t.Enabled, t.Kind, t.AccountID, t.ConversationID, t.AlarmAt, string(raw), t.ID, followupID, t.Revision)
	}
	if err != nil {
		return t, err
	}
	n, err := changed.RowsAffected()
	if err != nil {
		return t, err
	}
	if n != 1 {
		return t, ErrInboxFollowupRevision
	}
	t.Revision++
	t.Profile, t.FollowupID = profile, followupID
	// Advance the parent CAS as trigger configuration is part of the reviewed thread.
	if _, err := saveInboxFollowupTx(ctx, tx, profile, f, ts, label); err != nil {
		return t, err
	}
	if a != nil {
		if err := a.record(ctx, tx, profile, f.ID, ts, "followup_trigger_updated"); err != nil {
			return t, err
		}
	}
	return t, tx.Commit()
}

// NextInboxFollowupAlarm finds the next unqueued occurrence, strictly after now.
func (s *Store) NextInboxFollowupAlarm(ctx context.Context, profile string, now int64) (int64, error) {
	var due sql.NullInt64
	err := s.queryer().QueryRowContext(ctx, `SELECT MIN(t.alarm_at)
 FROM most_followup_trigger t JOIN most_inbox_followup f ON f.id=t.followup_id
 WHERE f.profile_id=? AND f.closed_ts=0 AND t.kind='alarm' AND t.enabled=1 AND t.alarm_at>?
 AND COALESCE(json_extract(t.config,'$.starts_at'),0)<=t.alarm_at
 AND (COALESCE(json_extract(t.config,'$.expires_at'),0)=0 OR json_extract(t.config,'$.expires_at')>t.alarm_at)
 AND NOT EXISTS(SELECT 1 FROM most_followup_run r WHERE r.trigger_id=t.id AND r.trigger_revision=t.revision)`, profile, now).Scan(&due)
	return due.Int64, err
}
