package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"

	trk "most/core/tracking"
)

const followupTrackingAccount = "tracking:device"
const maxFollowupTrackingSources = 128

// TrackingOrigin identifies the original message behind a synthetic Tracking item.
type TrackingOrigin struct {
	Source         string `json:"source"`
	ItemID         int64  `json:"source_item_id"`
	ConversationID int64  `json:"source_conversation_id"`
	NativeID       string `json:"source_native_id"`
}

type FollowupTrackingTarget struct {
	ConversationID int64
	Title          string
	Anchor         string
	Sources        []InboxFollowupSource
}

// FollowupTrackingCandidates returns stable synthetic item IDs from authenticated
// sources. Call FollowupTrackingTarget before displaying a candidate to the user.
func (s *Store) FollowupTrackingCandidates(ctx context.Context, query string, limit int) ([]int64, error) {
	title, match := containsFolded("c.title", query)
	key, _ := containsFolded("k.value", query)
	rows, err := s.queryer().QueryContext(ctx, `SELECT min(p.id) FROM most_tracking t
		JOIN most_conversation c ON c.id=t.conversation_id AND c.account_id=?
		JOIN most_item p ON p.conversation_id=c.id AND +p.account_id=c.account_id AND p.kind='tracking' AND p.event_type='most.tracking'
		JOIN most_tracking_source src ON src.tracking_id=t.id AND src.authenticated=1
			AND src.item_native_id=CASE WHEN json_valid(p.payload) THEN json_extract(p.payload,'$.source_native_id') END
		WHERE t.kind IN (?,?) AND (?='' OR `+title+` OR EXISTS(
			SELECT 1 FROM most_tracking_key k WHERE k.tracking_id=t.id AND `+key+`))
		GROUP BY t.id ORDER BY t.updated_ts DESC,t.id DESC LIMIT ?`,
		followupTrackingAccount, trk.KindDelivery, trk.KindFlight, query, match, match, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// FollowupTrackingTarget rechecks all originals shown in the Tracking detail.
// The witness item keeps its own ID when Tracking moves it into a merged chat.
func (s *Store) FollowupTrackingTarget(ctx context.Context, members *Membership, profile string, witness int64) (*FollowupTrackingTarget, error) {
	var trackingID, conversationID int64
	err := s.queryer().QueryRowContext(ctx, `SELECT t.id,t.conversation_id FROM most_tracking t
		JOIN most_item p ON p.conversation_id=t.conversation_id AND p.account_id=? AND p.kind='tracking' AND p.event_type='most.tracking'
		WHERE p.id=? AND t.kind IN (?,?)`, followupTrackingAccount, witness, trk.KindDelivery, trk.KindFlight).
		Scan(&trackingID, &conversationID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	chat, err := s.GetConversation(ctx, conversationID)
	if err != nil || chat == nil || chat.AccountID != followupTrackingAccount || chat.Network != "tracking" ||
		chat.ArchiveReadOnly || chat.Request || !members.In(chat, profile) || members.Excluded(ThreadIDOf(chat), profile) {
		return nil, err
	}
	projection, count, err := s.followupTrackingProjection(ctx, trackingID, conversationID)
	if err != nil || len(projection) == 0 || len(projection) != count {
		return nil, err
	}
	target := FollowupTrackingTarget{ConversationID: chat.ID, Title: chat.Title}
	seen := make(map[string]bool, len(projection))
	for _, row := range projection {
		if seen[row.origin.NativeID] {
			return nil, nil
		}
		seen[row.origin.NativeID] = true
		source, err := s.exactFollowupTrackingSource(ctx, members, profile, row.origin)
		if err != nil || source == nil {
			return nil, err
		}
		target.Sources = append(target.Sources, *source)
		if row.id == witness && row.authenticated {
			raw, _ := json.Marshal([4]string{row.native, source.AccountID, source.ChatNativeID, source.ItemNativeID})
			hash := sha256.Sum256(raw)
			target.Anchor = base64.RawURLEncoding.EncodeToString(hash[:])
		}
	}
	if target.Anchor == "" {
		return nil, nil
	}
	return &target, nil
}

type followupTrackingProjectionRow struct {
	id            int64
	native        string
	origin        TrackingOrigin
	authenticated bool
}

func (s *Store) followupTrackingProjection(ctx context.Context, trackingID, conversationID int64) ([]followupTrackingProjectionRow, int, error) {
	var count int
	if err := s.queryer().QueryRowContext(ctx, `SELECT count(*) FROM most_tracking_source
		WHERE tracking_id=? AND method NOT IN ('service','user',?)`, trackingID, trk.MethodReviewed).Scan(&count); err != nil || count == 0 || count > maxFollowupTrackingSources {
		return nil, count, err
	}
	rows, err := s.queryer().QueryContext(ctx, `SELECT p.id,p.native_id,p.account_id,p.kind,p.event_type,p.payload,src.authenticated
		FROM most_item p LEFT JOIN most_tracking_source src ON src.tracking_id=?
			AND src.item_native_id=CASE WHEN json_valid(p.payload) THEN json_extract(p.payload,'$.source_native_id') END
		WHERE p.conversation_id=? AND p.relation_type='' AND
			coalesce(CASE WHEN json_valid(p.payload) THEN json_extract(p.payload,'$.source') END,'') NOT IN ('service','user','reminder',?)
		ORDER BY p.id LIMIT ?`, trackingID, conversationID, trk.MethodReviewed, maxFollowupTrackingSources+1)
	if err != nil {
		return nil, count, err
	}
	defer rows.Close()
	out := make([]followupTrackingProjectionRow, 0, count)
	for rows.Next() {
		var row followupTrackingProjectionRow
		var account, kind, event, payload string
		var auth sql.NullBool
		if err := rows.Scan(&row.id, &row.native, &account, &kind, &event, &payload, &auth); err != nil {
			return nil, count, err
		}
		if account != followupTrackingAccount || kind != "tracking" || event != "most.tracking" ||
			!auth.Valid || json.Unmarshal([]byte(payload), &row.origin) != nil {
			return nil, count, nil
		}
		row.authenticated = auth.Bool
		out = append(out, row)
	}
	return out, count, rows.Err()
}

func (s *Store) exactFollowupTrackingSource(ctx context.Context, members *Membership, profile string, origin TrackingOrigin) (*InboxFollowupSource, error) {
	if origin.ItemID <= 0 || origin.ConversationID <= 0 || origin.NativeID == "" {
		return nil, nil
	}
	item, err := s.AnalyzerUnredactedItem(ctx, origin.ItemID)
	if err != nil || item == nil || item.Redacted || item.FromMe || item.ArchiveReadOnly || item.RelationType != "" ||
		item.NativeID != origin.NativeID || item.ConversationID != origin.ConversationID {
		return nil, err
	}
	chat, err := s.GetConversation(ctx, origin.ConversationID)
	if err != nil || chat == nil || chat.NativeID == "" || chat.AccountID != item.AccountID || chat.ArchiveReadOnly || chat.Request ||
		!members.In(chat, profile) || members.Excluded(ThreadIDOf(chat), profile) {
		return nil, err
	}
	if origin.Source == "email" && item.Kind == "email" {
		switch chat.Network {
		case "gmail", "outlook", "imap", "pop3":
		default:
			return nil, nil
		}
	} else if origin.Source != "sms" || item.Kind != "message" || chat.Network != "gmessages" || chat.Kind != "dm" {
		return nil, nil
	}
	if IncognitoEligible(chat) {
		private, err := s.ShowInIncognito(ctx, chat)
		if err != nil || private {
			return nil, err
		}
	}
	blocked, err := s.followupSourceBlocked(ctx, chat.ID, item.ID, false)
	if err != nil || blocked {
		return nil, err
	}
	return &InboxFollowupSource{AccountID: item.AccountID, ConversationID: chat.ID, ItemID: item.ID,
		ChatNativeID: chat.NativeID, ItemNativeID: item.NativeID}, nil
}
