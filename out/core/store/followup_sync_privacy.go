package store

import (
	"context"
	"database/sql"
	"errors"
)

// Follow-up text can describe its evidence. Export it only if every attached source is a
// verified direct Global source. The evidence IDs themselves never enter the wire projection.
func followupSyncEligible(ctx context.Context, tx *sql.Tx, state InboxFollowupState) (bool, error) {
	sources := append([]InboxFollowupSource(nil), state.Sources...)
	if len(sources) == 0 && len(state.Links) == 0 {
		return true, nil
	}
	view := &Store{readTx: tx}
	members, err := view.LoadMembership(ctx)
	if err != nil {
		return false, err
	}
	for _, link := range state.Links {
		switch link.Kind {
		case "chat":
			sources = append(sources, InboxFollowupSource{ConversationID: link.ID})
		case "message", "email", "event":
			sources = append(sources, InboxFollowupSource{ConversationID: link.ConversationID, ItemID: link.ID})
		case "tracking":
			target, err := view.FollowupTrackingTarget(ctx, members, GlobalProfile, link.ID)
			if err != nil || target == nil || link.Anchor == "" || target.Anchor != link.Anchor {
				return false, err
			}
			sources = append(sources, target.Sources...)
		default:
			return false, nil
		}
	}
	if len(sources) > 2*InboxFollowupEntryLinkLimit {
		return false, nil
	}
	for _, source := range sources {
		conv, err := view.ConversationLite(ctx, source.ConversationID)
		if err != nil {
			return false, err
		}
		if conv == nil || conv.Network == "" || conv.Network == "muxai" || conv.ArchiveReadOnly ||
			(source.AccountID != "" && source.AccountID != conv.AccountID) ||
			(source.ChatNativeID != "" && source.ChatNativeID != conv.NativeID) ||
			len(members.Claims(conv, true)) != 0 || members.Assigned(ThreadIDOf(conv)) != "" || len(members.excluded[ThreadIDOf(conv)]) != 0 {
			return false, nil
		}
		if IncognitoEligible(conv) {
			private, err := view.ShowInIncognito(ctx, conv)
			if err != nil || private {
				return false, err
			}
		}
		if source.ItemID > 0 {
			item, err := view.AnalyzerUnredactedItem(ctx, source.ItemID)
			if err != nil {
				return false, err
			}
			if item == nil || item.AccountID != conv.AccountID || item.ConversationID != conv.ID || item.ArchiveReadOnly ||
				(item.Kind != "message" && item.Kind != "email" && item.Kind != "event") ||
				item.RelationType != "" || (source.ItemNativeID != "" && source.ItemNativeID != item.NativeID) {
				return false, nil
			}
		} else if conv.Kind != "dm" && conv.Kind != "group" {
			return false, nil
		}
		blocked, err := view.followupSourceBlocked(ctx, conv.ID, source.ItemID, true)
		if err != nil || blocked {
			return false, err
		}
	}
	return true, nil
}

func (s *Store) followupSourceBlocked(ctx context.Context, conversation, item int64, excludeArchived bool) (bool, error) {
	var blocked bool
	err := s.queryer().QueryRowContext(ctx, `WITH participants(id) AS (
			SELECT identity_id FROM most_conversation_identity WHERE conversation_id=?1
			UNION SELECT sender_identity_id FROM most_item WHERE id=?2
			UNION SELECT identity_id FROM most_item_identity WHERE item_id=?2
		), relevant(id) AS (
			SELECT id FROM participants
			UNION SELECT identity_id FROM most_person_identity p WHERE p.person_id IN (
				SELECT person_id FROM most_person_identity WHERE identity_id IN (SELECT id FROM participants)
				UNION SELECT thread_person_id FROM most_conversation WHERE id=?1)
		)
		SELECT (?3 AND c.archived) OR EXISTS(SELECT 1 FROM most_request_chat r WHERE r.conversation_id=c.id) OR EXISTS(
			SELECT 1 FROM most_identity i JOIN relevant r ON r.id=i.id
			WHERE EXISTS(SELECT 1 FROM most_person_mark m WHERE m.network=i.network AND m.native_id=i.native_id AND m.mark IN ('hidden','blocked'))
			OR EXISTS(SELECT 1 FROM most_forgotten_identity f WHERE f.network=i.network AND f.native_id=i.native_id)
		) FROM most_conversation c WHERE c.id=?1`, conversation, item, excludeArchived).Scan(&blocked)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	return blocked, err
}
