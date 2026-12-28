package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
)

var ErrAnalyzerScopeChanged = errors.New("Analyzer scope changed; reload and retry")

const analyzerProviderApprovalScope = "analyzer.provider_approval"

type AnalyzerScope struct {
	Generation int64
	Enabled    bool
	Approval   string
}

func (s *Store) AnalyzerScope(ctx context.Context, profile string) (AnalyzerScope, error) {
	scope := AnalyzerScope{Enabled: true}
	err := s.queryer().QueryRowContext(ctx, `SELECT generation,enabled,COALESCE((
		SELECT value FROM most_pref WHERE scope=? AND key=profile_id),'') FROM most_analyzer_scope WHERE profile_id=?`,
		analyzerProviderApprovalScope, profile).Scan(&scope.Generation, &scope.Enabled, &scope.Approval)
	if errors.Is(err, sql.ErrNoRows) {
		return scope, nil
	}
	return scope, err
}

func (s *Store) AnalyzerCalls(ctx context.Context, profile, day string) (int, error) {
	var count int
	err := s.queryer().QueryRowContext(ctx, `SELECT count(*) FROM most_analyzer_run WHERE profile_id=? AND day=? AND charged=1`, profile, day).Scan(&count)
	return count, err
}

// LegacyAnalyzerCalls excludes managed attempts already charged to the shared Background AI budget.
func (s *Store) LegacyAnalyzerCalls(ctx context.Context, profile, day string) (int, error) {
	var count int
	err := s.queryer().QueryRowContext(ctx, `SELECT max(0,
		(SELECT count(*) FROM most_analyzer_run WHERE profile_id=? AND day=? AND charged=1) -
		coalesce((SELECT runs FROM most_muxai_budget WHERE day=? AND scope=? AND key=?),0))`,
		profile, day, day, IncomingBudgetScope, profile).Scan(&count)
	return count, err
}

type AnalyzerReview struct {
	Ref      AnalyzerRef
	TS       int64
	Proposal string
}

func (s *Store) AnalyzerReviews(ctx context.Context, profile string) ([]AnalyzerReview, error) {
	rows, err := s.queryer().QueryContext(ctx, `SELECT item_id,conversation_id,fingerprint,last_ts,proposal
	FROM most_analyzer_ref WHERE profile_id=? AND pending=0 AND proposal<>'' ORDER BY last_ts DESC,item_id DESC LIMIT 100`, profile)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var reviews []AnalyzerReview
	for rows.Next() {
		var r AnalyzerReview
		if err := rows.Scan(&r.Ref.ItemID, &r.Ref.ConversationID, &r.Ref.Fingerprint, &r.TS, &r.Proposal); err != nil {
			return nil, err
		}
		reviews = append(reviews, r)
	}
	return reviews, rows.Err()
}

var ErrAnalyzerReviewChanged = errors.New("Analyzer review changed; reload and retry")

// AnalyzerTriggerAcceptance binds a user-approved edit to the saved Analyzer proposal.
type AnalyzerTriggerAcceptance struct {
	Sequence, TriggerID, TriggerRevision, RunID int64
	Proposal                                    string
	Source                                      *AnalyzerRef
}

func (a AnalyzerTriggerAcceptance) check(ctx context.Context, tx *sql.Tx, f InboxFollowup) error {
	var present bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM most_followup_entry e
		JOIN most_followup_trigger t ON e.followup_id=t.followup_id
		WHERE e.followup_id=? AND e.sequence=? AND e.revision=? AND e.kind='trigger' AND e.status='review' AND e.result=?
		AND t.id=? AND t.revision=?)`, f.ID, a.Sequence, f.Revision, a.Proposal, a.TriggerID, a.TriggerRevision).Scan(&present)
	if err == nil && !present {
		return ErrInboxFollowupRevision
	}
	return err
}

func (a AnalyzerTriggerAcceptance) record(ctx context.Context, tx *sql.Tx, profile string, id, ts int64, reason string) error {
	entry := AnalyzerActivity{TS: ts, RunID: a.RunID, Phase: "applied", Reason: reason, FollowupID: id, ModelInvoked: true}
	if a.Source != nil {
		entry.Refs = []AnalyzerRef{*a.Source}
	}
	return appendAnalyzerActivity(ctx, tx, profile, entry)
}

// ConsumeAnalyzerReview atomically turns one staged revision into a local write or dismisses it.
func (s *Store) ConsumeAnalyzerReview(ctx context.Context, profile string, itemID, ts int64,
	prepare func(*Store, AnalyzerReview, int64) (*InboxFollowup, string, error)) (*InboxFollowup, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	reader := analyzerTxStore(s, tx)
	prefs, err := reader.Prefs(ctx, "")
	if err != nil {
		return nil, err
	}
	active := prefs["profile.active"]
	if active == "" {
		active = GlobalProfile
	}
	if active != profile {
		return nil, ErrInboxFollowupProfile
	}
	scope, err := reader.AnalyzerScope(ctx, profile)
	if err != nil {
		return nil, err
	}
	var r AnalyzerReview
	r.Ref.ItemID = itemID
	err = tx.QueryRowContext(ctx, `SELECT conversation_id,fingerprint,last_ts,proposal FROM most_analyzer_ref
		WHERE profile_id=? AND item_id=? AND pending=0 AND proposal<>''`, profile, itemID).
		Scan(&r.Ref.ConversationID, &r.Ref.Fingerprint, &r.TS, &r.Proposal)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAnalyzerReviewChanged
	}
	if err != nil {
		return nil, err
	}
	f, label, err := prepare(reader, r, scope.Generation)
	if err != nil {
		return nil, err
	}
	var outcome string
	if f != nil {
		outcome = "followup_updated"
		if f.ID == 0 {
			outcome = "followup_created"
		}
		saved, err := saveInboxFollowupTx(ctx, tx, profile, *f, ts, label)
		if err != nil {
			return nil, err
		}
		f = &saved
	}
	if _, err := tx.ExecContext(ctx, `UPDATE most_analyzer_ref SET proposal='' WHERE profile_id=? AND item_id=?`, profile, itemID); err != nil {
		return nil, err
	}
	phase, reason := "dismissed", "dismissed"
	if f != nil || label != "" {
		phase, reason = "applied", "accepted"
	}
	activity := AnalyzerActivity{TS: ts, Phase: phase, Reason: reason, Refs: []AnalyzerRef{r.Ref}, ModelInvoked: true}
	if f != nil {
		activity.FollowupID = f.ID
		activity.Reason = outcome
	}
	history, err := readAnalyzerActivity(ctx, tx, profile)
	if err != nil {
		return nil, err
	}
	for i := len(history) - 1; i >= 0; i-- {
		row := history[i]
		if row.Phase == "proposal" && row.FollowupID == 0 && slices.Contains(row.Refs, r.Ref) {
			activity.RunID = row.RunID
			break
		}
	}
	if err := appendAnalyzerActivity(ctx, tx, profile, activity); err != nil {
		return nil, err
	}
	return f, tx.Commit()
}
