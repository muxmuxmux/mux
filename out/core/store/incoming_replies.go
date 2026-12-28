package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

const (
	incomingReplyScope = "muxai.incoming.reply"
	incomingReplyLimit = 256
	IncomingReplyTTL   = 24 * time.Hour
)

// IncomingReplySuggestion is a short-lived local suggestion, separate from drafts and the reply bank.
type IncomingReplySuggestion struct {
	Ref        AnalyzerRef
	Chat       AnalyzerChat
	Position   int64
	Generation int64
	Text       string
}

// IncomingReplyPosition proves that itemID still names the latest base chat message. The insertion
// position also changes after a backdated message or a message edit is stored.
func (s *Store) IncomingReplyPosition(ctx context.Context, conversationID, itemID int64) (int64, error) {
	var latest, lastInserted int64
	err := s.queryer().QueryRowContext(ctx, `SELECT it.id,
		(SELECT MAX(o.id) FROM most_item o WHERE o.conversation_id = it.conversation_id AND o.kind = 'message')
		FROM most_item it WHERE it.conversation_id = ? AND it.kind = 'message' AND it.relation_type = ''
		ORDER BY it.ts DESC, it.id DESC LIMIT 1`, conversationID).Scan(&latest, &lastInserted)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil || latest != itemID {
		return 0, err
	}
	return lastInserted, nil
}

func incomingReplyKey(profile string, conversationID int64) string {
	return profile + "/" + strconv.FormatInt(conversationID, 10)
}

func (s *Store) IncomingReply(ctx context.Context, profile string, conversationID, now int64) (*IncomingReplySuggestion, int64, error) {
	var raw string
	var created int64
	err := s.queryer().QueryRowContext(ctx, `SELECT value, updated_ts FROM most_pref
		WHERE scope = ? AND key = ? AND updated_ts > ? AND updated_ts <= ?`, incomingReplyScope,
		incomingReplyKey(profile, conversationID), now-IncomingReplyTTL.Milliseconds(), now).Scan(&raw, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	var reply IncomingReplySuggestion
	if err = json.Unmarshal([]byte(raw), &reply); err != nil {
		return nil, 0, err
	}
	return &reply, created + IncomingReplyTTL.Milliseconds(), nil
}

// saveIncomingReply runs inside the successful incoming batch transaction. It is intentionally
// absent from the generic preferences API, device sync and portable projections.
func (s *Store) saveIncomingReply(ctx context.Context, b AnalyzerBatch, now int64, reply IncomingReplySuggestion) error {
	position, err := s.IncomingReplyPosition(ctx, reply.Ref.ConversationID, reply.Ref.ItemID)
	if err != nil || position == 0 || position != reply.Position || reply.Generation != b.Generation {
		return err
	}
	conv, err := s.GetConversation(ctx, reply.Chat.ID)
	if err != nil || conv == nil || conv.ID != reply.Ref.ConversationID || conv.AccountID != reply.Chat.Account || conv.NativeID != reply.Chat.Native {
		return err
	}
	prefs, err := s.Prefs(ctx, "replies")
	if err != nil || prefs["chats"] == "0" {
		return err
	}
	old, _, err := s.IncomingReply(ctx, b.Profile, conv.ID, now)
	if err != nil || old != nil && old.Ref == reply.Ref && old.Position == position && old.Generation == b.Generation {
		return err
	}
	encoded, err := json.Marshal(reply)
	if err != nil {
		return err
	}
	if _, err = s.readTx.ExecContext(ctx, `DELETE FROM most_pref WHERE scope = ? AND updated_ts <= ?`,
		incomingReplyScope, now-IncomingReplyTTL.Milliseconds()); err != nil {
		return err
	}
	if _, err = s.readTx.ExecContext(ctx, `INSERT INTO most_pref (scope, key, value, updated_ts) VALUES (?, ?, ?, ?)
		ON CONFLICT (scope, key) DO UPDATE SET value = excluded.value, updated_ts = excluded.updated_ts`,
		incomingReplyScope, incomingReplyKey(b.Profile, conv.ID), string(encoded), now); err != nil {
		return err
	}
	_, err = s.readTx.ExecContext(ctx, `DELETE FROM most_pref WHERE scope = ? AND key IN (
		SELECT key FROM most_pref WHERE scope = ? ORDER BY updated_ts DESC, key LIMIT -1 OFFSET ?
	)`, incomingReplyScope, incomingReplyScope, incomingReplyLimit)
	return err
}
