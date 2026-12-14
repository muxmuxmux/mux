package store

import (
	"context"
	"database/sql"
	"errors"
)

var ErrAnalyzerScopeChanged = errors.New("Analyzer scope changed; reload and retry")

type AnalyzerScope struct {
	Generation int64
	Enabled    bool
}

func (s *Store) AnalyzerScope(ctx context.Context, profile string) (AnalyzerScope, error) {
	scope := AnalyzerScope{Enabled: true}
	err := s.queryer().QueryRowContext(ctx, `SELECT generation,enabled FROM most_analyzer_scope WHERE profile_id=?`, profile).
		Scan(&scope.Generation, &scope.Enabled)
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
	if f != nil {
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
	if err := appendAnalyzerActivity(ctx, tx, profile, AnalyzerActivity{TS: ts, Phase: phase, Reason: reason, Refs: []AnalyzerRef{r.Ref}, ModelInvoked: true}); err != nil {
		return nil, err
	}
	return f, tx.Commit()
}
