package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	ErrInboxFollowupMissing  = errors.New("follow-up is unavailable in the active profile")
	ErrInboxFollowupRevision = errors.New("follow-up changed; reload and retry")
	ErrInboxFollowupProfile  = errors.New("the active profile changed")
)

type InboxFollowupSource struct {
	ConversationID int64
	ItemID         int64
	AccountID      string
	ChatNativeID   string
	ItemNativeID   string
}

type InboxFollowupState struct {
	Title      string                `json:"title"`
	Status     string                `json:"status"`
	Progress   string                `json:"progress"`
	DueTS      int64                 `json:"due_ts"`
	ClosedTS   int64                 `json:"closed_ts"`
	Content    string                `json:"content,omitempty"`
	Summary    string                `json:"summary,omitempty"`
	NextAction string                `json:"next_action,omitempty"`
	Avatar     *InboxFollowupAvatar  `json:"avatar,omitempty"`
	Links      []InboxFollowupLink   `json:"-"`
	Sources    []InboxFollowupSource `json:"-"`
}

type inboxFollowupSnapshot struct {
	InboxFollowupState
	Sources []InboxFollowupSource `json:"sources"`
	Links   []InboxFollowupLink   `json:"links,omitempty"`
}

type InboxFollowup struct {
	InboxFollowupState
	ID         int64 `json:"id"`
	Revision   int64 `json:"revision"`
	ActivityTS int64 `json:"activity_ts"`
}

type InboxFollowupHistory struct {
	Revision int64  `json:"revision"`
	TS       int64  `json:"ts"`
	Text     string `json:"text"`
}

func scanInboxFollowup(row interface{ Scan(...any) error }) (InboxFollowup, error) {
	var f InboxFollowup
	var raw string
	if err := row.Scan(&f.ID, &f.Revision, &f.ActivityTS, &raw); err != nil {
		return f, err
	}
	state, err := decodeInboxFollowup(raw)
	f.InboxFollowupState = state
	return f, err
}

func decodeInboxFollowup(raw string) (InboxFollowupState, error) {
	var snapshot inboxFollowupSnapshot
	err := json.Unmarshal([]byte(raw), &snapshot)
	snapshot.InboxFollowupState.Sources = snapshot.Sources
	snapshot.InboxFollowupState.Links = snapshot.Links
	return snapshot.InboxFollowupState, err
}

func (s *Store) InboxFollowup(ctx context.Context, profile string, id int64) (InboxFollowup, error) {
	f, err := scanInboxFollowup(s.queryer().QueryRowContext(ctx, `SELECT id, revision, activity_ts, snapshot
		FROM most_inbox_followup WHERE profile_id = ? AND id = ?`, profile, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrInboxFollowupMissing
	}
	return f, err
}

func (s *Store) InboxFollowups(ctx context.Context, profile string, past bool, query string, beforeTS, beforeID int64, limit int) ([]InboxFollowup, error) {
	return s.SearchInboxFollowups(ctx, profile, past, false, query, beforeTS, beforeID, 0, 0, limit)
}

func (s *Store) SearchInboxFollowups(ctx context.Context, profile string, past, unreadOnly bool, query string, beforeTS, beforeID, from, to int64, limit int) ([]InboxFollowup, error) {
	column, predicate := "activity_ts", "closed_ts = 0"
	if past {
		column, predicate = "closed_ts", "closed_ts <> 0"
	}
	// SQLite lowercases only ASCII letters, so a query with any other letter is matched here.
	sqlQuery, sqlLimit, unicodeQuery := query, limit, inboxFollowupQueryNeedsFold(query)
	if unicodeQuery {
		query, sqlQuery, sqlLimit = strings.ToLower(query), "", -1
	}
	rows, err := s.queryer().QueryContext(ctx, `SELECT id, revision, activity_ts, snapshot FROM most_inbox_followup
		WHERE profile_id = ? AND `+predicate+` AND
		(? = '' OR instr(lower(title), ?) > 0 OR instr(lower(progress), ?) > 0
		  OR instr(lower(coalesce(json_extract(snapshot,'$.content'),'')), ?) > 0
		  OR instr(lower(coalesce(json_extract(snapshot,'$.summary'),'')), ?) > 0)
        AND (? = 0 OR `+column+` >= ?) AND (? = 0 OR `+column+` < ?)
        AND (NOT ? OR EXISTS(SELECT 1 FROM most_followup_entry e
         WHERE e.followup_id=most_inbox_followup.id AND e.sequence>most_inbox_followup.read_through))
		AND (? = 0 OR (`+column+`,id) < (?,?))
		ORDER BY `+column+` DESC,id DESC LIMIT ?`, profile, sqlQuery, sqlQuery, sqlQuery, sqlQuery, sqlQuery, from, from, to, to, unreadOnly, beforeID, beforeTS, beforeID, sqlLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	results := make([]InboxFollowup, 0)
	for rows.Next() {
		if unicodeQuery && limit >= 0 && len(results) >= limit {
			break
		}
		f, err := scanInboxFollowup(rows)
		if err != nil {
			return nil, err
		}
		if unicodeQuery && !inboxFollowupMatchesFolded(f.InboxFollowupState, query) {
			continue
		}
		results = append(results, f)
	}
	return results, rows.Err()
}

// ActiveInboxFollowupsWithChatConnections returns candidates whose saved
// sources or links can place them in a chat. Core checks current access and identity.
func (s *Store) ActiveInboxFollowupsWithChatConnections(ctx context.Context, profile string) ([]InboxFollowup, error) {
	rows, err := s.queryer().QueryContext(ctx, `SELECT id, revision, activity_ts, snapshot
		FROM most_inbox_followup WHERE profile_id = ? AND closed_ts = 0 AND (
			json_array_length(snapshot, '$.sources') > 0 OR EXISTS (
				SELECT 1 FROM json_each(snapshot, '$.links') AS link
				WHERE link.value ->> '$.kind' IN ('chat', 'message', 'email')
			)
		) ORDER BY activity_ts DESC, id DESC`, profile)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var results []InboxFollowup
	for rows.Next() {
		f, err := scanInboxFollowup(rows)
		if err != nil {
			return nil, err
		}
		results = append(results, f)
	}
	return results, rows.Err()
}

func inboxFollowupQueryNeedsFold(query string) bool {
	for i := range len(query) {
		if query[i] >= utf8.RuneSelf {
			return true
		}
	}
	return false
}

// inboxFollowupMatchesFolded looks for an already lowercased query in the searched fields.
func inboxFollowupMatchesFolded(f InboxFollowupState, query string) bool {
	for _, field := range []string{f.Title, f.Progress, f.Content, f.Summary} {
		if strings.Contains(strings.ToLower(field), query) {
			return true
		}
	}
	return false
}

// AnalyzerUnredactedItem applies the timeline redaction check in the caller's transaction.
func (s *Store) AnalyzerUnredactedItem(ctx context.Context, id int64) (*Item, error) {
	it, err := scanItem(s.queryer().QueryRowContext(ctx, `SELECT `+itemCols+itemFrom+`
		WHERE it.id = ? AND NOT EXISTS (
			SELECT 1 FROM most_item d WHERE d.relates_to = it.native_id AND d.relates_to <> ''
				AND d.relation_type = 'redaction' AND d.send_status <> 'failed'
		)`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return it, err
}

// AnalyzerLinkedFollowupCandidates bounds snapshot decoding after filtering by exact chat.
func (s *Store) AnalyzerLinkedFollowupCandidates(ctx context.Context, profile string, chat AnalyzerChat, limit int) ([]InboxFollowup, error) {
	rows, err := s.queryer().QueryContext(ctx, `SELECT id, revision, activity_ts, snapshot
		FROM most_inbox_followup AS f WHERE profile_id = ? AND closed_ts = 0 AND EXISTS (
			SELECT 1 FROM json_each(f.snapshot, '$.sources') AS source
			WHERE source.value ->> '$.ConversationID' = ?
				AND source.value ->> '$.AccountID' = ?
				AND source.value ->> '$.ChatNativeID' = ?
		) LIMIT ?`, profile, chat.ID, chat.Account, chat.Native, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var results []InboxFollowup
	for rows.Next() {
		f, err := scanInboxFollowup(rows)
		if err != nil {
			return nil, err
		}
		results = append(results, f)
	}
	return results, rows.Err()
}

func (s *Store) InboxFollowupHistory(ctx context.Context, profile string, id, revision int64) ([]InboxFollowupHistory, error) {
	rows, err := s.queryer().QueryContext(ctx, `SELECT h.revision,h.ts,h.label
		FROM most_inbox_followup_history h JOIN most_inbox_followup f ON f.id = h.followup_id
		WHERE f.profile_id = ? AND f.id = ? AND h.revision <= ? ORDER BY h.revision DESC LIMIT 100`, profile, id, revision)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]InboxFollowupHistory, 0)
	for rows.Next() {
		var h InboxFollowupHistory
		if err := rows.Scan(&h.Revision, &h.TS, &h.Text); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) InboxFollowupUndoState(ctx context.Context, profile string, id, revision int64) (InboxFollowupState, bool, error) {
	var raw string
	err := s.queryer().QueryRowContext(ctx, `SELECT prior.snapshot FROM most_inbox_followup f
		JOIN most_inbox_followup_history current ON current.followup_id = f.id AND current.revision = f.revision
		JOIN most_inbox_followup_history prior ON prior.followup_id = f.id AND prior.revision = f.revision - 1
		WHERE f.profile_id = ? AND f.id = ? AND f.revision = ? AND current.label NOT IN ('Undid last change','Added trigger','Updated trigger','Removed trigger','Synced from your device')`,
		profile, id, revision).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return InboxFollowupState{}, false, nil
	}
	if err != nil {
		return InboxFollowupState{}, false, err
	}
	state, err := decodeInboxFollowup(raw)
	return state, true, err
}

func (s *Store) SaveInboxFollowup(ctx context.Context, profile string, f InboxFollowup, ts int64, label string) (InboxFollowup, error) {
	return s.saveInboxFollowup(ctx, profile, f, ts, label, nil)
}

func (s *Store) AcceptAnalyzerFollowupUpdate(ctx context.Context, profile string, f InboxFollowup, ts int64, a AnalyzerTriggerAcceptance) (InboxFollowup, error) {
	return s.saveInboxFollowup(ctx, profile, f, ts, "Updated follow-up", &a)
}

func (s *Store) saveInboxFollowup(ctx context.Context, profile string, f InboxFollowup, ts int64, label string, a *AnalyzerTriggerAcceptance) (InboxFollowup, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return f, err
	}
	defer tx.Rollback()
	var active string
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(
		(SELECT value FROM most_pref WHERE scope = '' AND key = 'profile.active'), ''), ?)`, GlobalProfile).Scan(&active)
	if err != nil {
		return f, err
	}
	if active != profile {
		return f, ErrInboxFollowupProfile
	}
	if a != nil {
		if err := a.check(ctx, tx, f); err != nil {
			return f, err
		}
	}
	f, err = saveInboxFollowupTx(ctx, tx, profile, f, ts, label)
	if err != nil {
		return f, err
	}
	if a != nil {
		if err := a.record(ctx, tx, profile, f.ID, ts, "followup_updated"); err != nil {
			return f, err
		}
	}
	return f, tx.Commit()
}

func saveInboxFollowupTx(ctx context.Context, tx *sql.Tx, profile string, f InboxFollowup, ts int64, label string) (InboxFollowup, error) {
	saved, err := writeInboxFollowupTx(ctx, tx, profile, f, ts, label)
	if err == nil && profile == GlobalProfile {
		err = writeLocalFollowupSync(ctx, tx, saved)
	}
	return saved, err
}

func writeInboxFollowupTx(ctx context.Context, tx *sql.Tx, profile string, f InboxFollowup, ts int64, label string) (InboxFollowup, error) {
	raw, err := json.Marshal(inboxFollowupSnapshot{InboxFollowupState: f.InboxFollowupState, Sources: f.Sources, Links: f.Links})
	if err != nil {
		return f, err
	}
	if f.ID == 0 {
		result, err := tx.ExecContext(ctx, `INSERT INTO most_inbox_followup(profile_id,revision,activity_ts,closed_ts,title,progress,snapshot)
			VALUES (?,1,?,?,?,?,?)`, profile, ts, f.ClosedTS, f.Title, f.Progress, string(raw))
		if err != nil {
			return f, err
		}
		f.ID, err = result.LastInsertId()
		if err != nil {
			return f, err
		}
	} else {
		result, err := tx.ExecContext(ctx, `UPDATE most_inbox_followup SET revision = revision + 1,
			activity_ts = ?, closed_ts = ?, title = ?, progress = ?, snapshot = ?
			WHERE profile_id = ? AND id = ? AND revision = ?`, ts, f.ClosedTS, f.Title, f.Progress, string(raw), profile, f.ID, f.Revision)
		if err != nil {
			return f, err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return f, err
		}
		if affected != 1 {
			return f, ErrInboxFollowupRevision
		}
	}
	f.ActivityTS = ts
	f.Revision++
	if _, err := tx.ExecContext(ctx, `INSERT INTO most_inbox_followup_history(followup_id,revision,ts,label,snapshot)
		VALUES (?,?,?,?,?)`, f.ID, f.Revision, ts, label, string(raw)); err != nil {
		return f, err
	}
	if err := appendInboxFollowupEntry(ctx, tx, f.ID, InboxFollowupEntry{
		Revision: f.Revision, TS: ts, Kind: "update", Operation: "revision:" + strconv.FormatInt(f.Revision, 10), Text: label,
	}); err != nil {
		return f, err
	}
	return f, nil
}
