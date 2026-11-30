package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// KindStoryFeed is a private bridge portal that supplies ephemeral stories, with no chat thread.
const KindStoryFeed = "story_feed"

// KindStory is a source story or a relation to one in that private portal.
const KindStory = "story"

func (s *Store) StoryFeedIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM most_conversation WHERE kind = 'story_feed'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// RecordProfileAbout accepts an update only for a known identity and its receiving account. Empty
// bodies retain the source timestamp, so an older update cannot resurrect the cleared About.
func (s *Store) RecordProfileAbout(ctx context.Context, accountID, network string, nativeIDs []string, body string, ts, expiresMS int64) (bool, error) {
	if len(nativeIDs) == 0 || ts <= 0 {
		return false, nil
	}
	args := []any{accountID, strings.TrimSpace(body), ts, expiresMS, network, accountID}
	for _, nativeID := range nativeIDs {
		args = append(args, nativeID)
	}
	res, err := s.DB.ExecContext(ctx, `
		INSERT INTO most_profile_about (account_id, identity_id, body, updated_ts, expires_ts)
		SELECT ?, i.id, ?, ?, ? FROM most_identity i
		WHERE i.network = ? AND EXISTS (SELECT 1 FROM most_account a WHERE a.id = ? AND a.network = i.network)
			AND i.native_id IN (`+placeholders(len(nativeIDs))+`)
		ON CONFLICT (account_id, identity_id) DO UPDATE SET body = excluded.body, updated_ts = excluded.updated_ts, expires_ts = excluded.expires_ts
		WHERE excluded.updated_ts > most_profile_about.updated_ts`, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

type ProfileAboutValue struct {
	Text        string `json:"text"`
	RemainingMS int64  `json:"remaining_ms,omitempty"`
}

const whatsappAboutFreshness = 24 * time.Hour

// ProfileAbout returns a provider field already received on this device. For an exact chat only the
// receiving account and a verified one-to-one participant qualify. A merged person follows the
// newest WhatsApp About update from its current identities, including a cleared value.
func (s *Store) ProfileAbout(ctx context.Context, personID, conversationID, nowMS int64) (ProfileAboutValue, error) {
	return s.ProfileAboutInAccounts(ctx, personID, conversationID, nowMS, nil)
}

func (s *Store) ProfileAboutInAccounts(ctx context.Context, personID, conversationID, nowMS int64, accounts map[string]bool) (ProfileAboutValue, error) {
	var where string
	var arg int64
	switch {
	case conversationID > 0:
		where, arg = `EXISTS (SELECT 1 FROM most_conversation c
			JOIN most_conversation_identity ci ON ci.conversation_id = c.id
			WHERE c.id = ? AND c.kind = 'dm' AND ci.identity_id = b.identity_id AND c.account_id = b.account_id)`, conversationID
	case personID > 0:
		where, arg = `i.network = 'whatsapp' AND EXISTS (SELECT 1 FROM most_person_identity pi WHERE pi.person_id = ? AND pi.identity_id = b.identity_id)`, personID
	default:
		return ProfileAboutValue{}, nil
	}
	args := []any{arg}
	if accounts != nil {
		for account, allowed := range accounts {
			if allowed {
				args = append(args, account)
			}
		}
		if len(args) == 1 {
			return ProfileAboutValue{}, nil
		}
		where += ` AND b.account_id IN (` + placeholders(len(args)-1) + `)`
	}
	var value ProfileAboutValue
	var network string
	var updatedMS, expiresMS int64
	err := s.DB.QueryRowContext(ctx, `SELECT b.body, i.network, b.updated_ts, b.expires_ts FROM most_profile_about b
  JOIN most_identity i ON i.id = b.identity_id WHERE `+where+
		` ORDER BY b.updated_ts DESC, b.account_id, b.identity_id LIMIT 1`, args...).Scan(&value.Text, &network, &updatedMS, &expiresMS)
	if errors.Is(err, sql.ErrNoRows) {
		return ProfileAboutValue{}, nil
	}
	if err != nil {
		return ProfileAboutValue{}, err
	}
	if updatedMS > nowMS {
		return ProfileAboutValue{}, nil
	}
	if network == "whatsapp" {
		expiresMS = updatedMS + whatsappAboutFreshness.Milliseconds()
	}
	if expiresMS > 0 && value.Text != "" {
		if expiresMS <= nowMS {
			return ProfileAboutValue{}, nil
		}
		value.RemainingMS = expiresMS - nowMS
	}
	return value, nil
}
