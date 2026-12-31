package store

import (
	"context"
	"slices"
	"strings"
)

// Prefer the local route when both copies of the same provider chat are in this Inbox scope.
// Match against the opaque keys used by history replication, without joining sources or copying
// their activity, permissions or identity links.
func (s *Store) preferLiveDeviceSyncChats(ctx context.Context, conversations []*Conversation) ([]*Conversation, error) {
	pairedChats := map[string]*Conversation{}
	liveChats := false
	for _, chat := range conversations {
		if chat.ArchiveReadOnly && strings.HasPrefix(chat.AccountID, deviceSyncAccountPrefix) {
			pairedChats[chat.NativeID] = chat
		} else if !chat.ArchiveReadOnly && (chat.Kind == "dm" || chat.Kind == "group") {
			liveChats = true
		}
	}
	if len(pairedChats) == 0 || !liveChats {
		return conversations, nil
	}
	locals, err := s.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	history, err := s.ListDeviceSyncAccounts(ctx)
	if err != nil {
		return nil, err
	}
	copies := map[string][]*Account{}
	for _, local := range locals {
		for _, copy := range history {
			if copy.DeviceSyncHistoryFor(local) {
				copies[local.ID] = append(copies[local.ID], copy)
			}
		}
	}
	pairs := map[int64]deviceSyncHubPair{}
	for _, live := range conversations {
		if live.ArchiveReadOnly || live.Kind != "dm" && live.Kind != "group" {
			continue
		}
		for _, copy := range copies[live.AccountID] {
			generation := copy.peerGeneration
			accountKey := deviceSyncAccountKey(generation, live.AccountID)
			chatKey := deviceSyncChatKey(generation, live.AccountID, live.NativeID)
			native := deviceSyncProjectedChatID(copy.PeerDeviceID, generation, accountKey, chatKey)
			paired := pairedChats[native]
			if paired != nil && paired.AccountID == copy.ID && paired.Kind == live.Kind && live.LastActivityTS >= paired.LastActivityTS {
				pairs[paired.ID] = deviceSyncHubPair{live, copy, accountKey, chatKey}
			}
		}
	}
	if len(pairs) == 0 {
		return conversations, nil
	}
	shadowed, err := s.coveredPairedChats(ctx, pairs)
	if err != nil {
		return nil, err
	}
	out := conversations[:0]
	for _, chat := range conversations {
		if !shadowed[chat.ID] {
			out = append(out, chat)
		}
	}
	return out, nil
}

type deviceSyncHubPair struct {
	local               *Conversation
	source              *Account
	accountKey, chatKey string
}

// Check only the newest paired message's timestamp in each already matched live chat. Both
// lookups use the conversation/time index, and the opaque item key distinguishes timestamp ties.
func (s *Store) coveredPairedChats(ctx context.Context, pairs map[int64]deviceSyncHubPair) (map[int64]bool, error) {
	ids := make([]int64, 0, len(pairs))
	for id := range pairs {
		ids = append(ids, id)
	}
	covered := map[int64]bool{}
	for batch := range slices.Chunk(ids, 400) {
		args := make([]any, 0, len(batch)*2)
		for _, id := range batch {
			args = append(args, pairs[id].local.ID, id)
		}
		rows, err := s.queryer().QueryContext(ctx, `WITH pairs(local, peer) AS (VALUES `+strings.TrimSuffix(strings.Repeat("(?,?),", len(batch)), ",")+`)
			SELECT pairs.peer, latest.native_id, item.native_id FROM pairs
			JOIN most_item latest ON latest.id = (SELECT newest.id FROM most_item newest
				WHERE newest.conversation_id = pairs.peer ORDER BY newest.ts DESC, newest.id DESC LIMIT 1)
			JOIN most_item item ON item.conversation_id = pairs.local AND item.ts = latest.ts
			WHERE item.kind = 'message' AND item.event_type = 'm.room.message' AND item.relation_type = ''
			AND item.send_status IN ('','sent','delivered','read')
			AND NOT EXISTS (SELECT 1 FROM most_item d WHERE d.conversation_id = pairs.local
				AND d.relates_to = item.native_id AND `+confirmedRedaction+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var pairedItem, localItem string
			if err := rows.Scan(&id, &pairedItem, &localItem); err != nil {
				rows.Close()
				return nil, err
			}
			if covered[id] {
				continue
			}
			pair := pairs[id]
			gen, peer := pair.source.peerGeneration, pair.source.PeerDeviceID
			key := deviceSyncItemKey(gen, pair.local.AccountID, pair.local.NativeID, localItem)
			if deviceSyncProjectedItemID(peer, gen, pair.accountKey, pair.chatKey, key) == pairedItem {
				covered[id] = true
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return covered, nil
}
