package store

import (
	"context"
	"database/sql"
	"errors"
)

const deviceSyncArchivePrefix = "device-sync-archive:"

// The journal key binds an import source and exact provider account. The archive projection binds
// each local conversation to its first materialized source, including later verified imports that
// append to that same conversation. Only the generation-scoped hash leaves this device.
const deviceSyncArchiveKeySQL = `'` + deviceSyncArchivePrefix + `'||json_array(
	CASE WHEN source.account_id<>'' AND source.provider_id<>'' THEN coalesce(nullif(origin.origin,''),source.archive_id)
		ELSE source.archive_id END,source.network,source.account_id,source.provider_id,
	CASE WHEN source.account_id='' THEN source.native_id ELSE '' END)`

const deviceSyncArchiveSourceSQL = `
	LEFT JOIN most_archive_chat imported ON imported.archive_chat_id=(
		CASE WHEN c.account_id LIKE 'archive-chat:%' THEN CAST(substr(c.account_id,length('archive-chat:')+1) AS INTEGER) END)
		AND imported.conversation_id=c.id AND c.account_id='archive-chat:'||imported.archive_chat_id
	LEFT JOIN most_current_archive_conversation source ON source.id=imported.archive_chat_id
	LEFT JOIN most_archive_origin origin ON origin.archive_id=source.archive_id`

const deviceSyncArchiveNotPeerSQL = `source.account_id NOT LIKE 'device-sync:%'
	AND source.native_id NOT LIKE 'device-sync-chat/%'`

const deviceSyncArchiveItemKeySQL = `SELECT ` + deviceSyncArchiveKeySQL + `,c.native_id,i.native_id
	FROM most_item i JOIN most_conversation c ON c.id=i.conversation_id AND c.account_id=i.account_id` + deviceSyncArchiveSourceSQL + `
	WHERE imported.profile_id='` + GlobalProfile + `' AND ` + deviceSyncArchiveNotPeerSQL + `
	AND i.kind='message' AND i.relation_type=''`

// Existing streams revisit saved rows without replacing their generation or any receiver cursor.
var deviceSyncArchiveSchema = `UPDATE most_device_sync_stream SET rescan=1;` +
	deviceSyncArchiveJournalTrigger("item_ai", "AFTER INSERT ON most_item",
		"new.account_id LIKE 'archive-chat:%'", "i.id=new.id") +
	deviceSyncArchiveJournalTrigger("item_bu", "BEFORE UPDATE OF account_id,conversation_id,kind,native_id,relation_type ON most_item",
		"old.account_id LIKE 'archive-chat:%'", "i.id=old.id") +
	deviceSyncArchiveJournalTrigger("item_au", "AFTER UPDATE OF account_id,conversation_id,kind,native_id,ts,from_me,blob_ref,relation_type,send_status ON most_item",
		"new.account_id LIKE 'archive-chat:%'", "i.id=new.id") +
	deviceSyncArchiveJournalTrigger("item_bd", "BEFORE DELETE ON most_item",
		"old.account_id LIKE 'archive-chat:%'", "i.id=old.id") +
	deviceSyncArchiveJournalTrigger("conversation_bd", "BEFORE DELETE ON most_conversation",
		"old.account_id LIKE 'archive-chat:%'", "c.id=old.id") +
	deviceSyncArchiveJournalTrigger("source_item_bd", "BEFORE DELETE ON most_current_archive_item",
		"old.kind='message'", "i.id IN (SELECT item_id FROM most_archive_message WHERE archive_item_id=old.id)") +
	deviceSyncArchiveJournalTrigger("source_chat_bd", "BEFORE DELETE ON most_current_archive_conversation",
		"old.kind IN ('dm','group')", "c.id IN (SELECT conversation_id FROM most_archive_chat WHERE archive_chat_id=old.id)")

func deviceSyncArchiveJournalTrigger(name, event, when, where string) string {
	return `
CREATE TRIGGER most_device_sync_archive_` + name + ` ` + event + `
WHEN EXISTS (SELECT 1 FROM most_device_sync_stream) AND (` + when + `) BEGIN
	INSERT OR REPLACE INTO most_device_sync_journal(account_id,conversation_native,item_native)
	` + deviceSyncArchiveItemKeySQL + ` AND (` + where + `);
END;
`
}

func readDeviceSyncArchiveChange(ctx context.Context, tx *sql.Tx, snapshot *Store, members *Membership, key deviceSyncKey,
	tombstone DeviceSyncChange) (DeviceSyncChange, error) {
	change := tombstone
	change.AccountName = "Imported archive history"
	var conversationID, itemID int64
	var archiveID string
	var sourceConversation, sourceItem int64
	err := tx.QueryRowContext(ctx, `SELECT c.id,i.id,source.network,c.kind,c.title,entry.sender_name,
		i.ts,i.from_me,entry.summary,entry.archive_id,original.source_id,entry.source_id
		FROM most_conversation c JOIN most_item i ON i.conversation_id=c.id AND i.account_id=c.account_id`+deviceSyncArchiveSourceSQL+`
		JOIN most_archive_message link ON link.item_id=i.id
		JOIN most_current_archive_item entry ON entry.id=link.archive_item_id AND i.native_id='archive-message/'||entry.id
		JOIN most_current_archive_conversation original ON original.id=entry.conversation_id
		JOIN most_archive_chat copied ON copied.archive_chat_id=original.id AND copied.conversation_id=c.id
		WHERE c.native_id=? AND i.native_id=? AND `+deviceSyncArchiveKeySQL+`=?
		AND imported.profile_id=? AND copied.profile_id=? AND `+deviceSyncArchiveNotPeerSQL+`
		AND original.account_id NOT LIKE 'device-sync:%' AND original.native_id NOT LIKE 'device-sync-chat/%'
		AND entry.native_id NOT LIKE 'device-sync-item/%' AND c.kind IN ('dm','group') AND original.kind IN ('dm','group')
		AND c.archived=0 AND NOT EXISTS (SELECT 1 FROM most_request_chat r WHERE r.conversation_id=c.id)
		AND i.kind='message' AND i.event_type='m.room.message' AND i.relation_type='' AND i.blob_ref=''
		AND entry.kind='message' AND entry.relation_type='' AND entry.retained=0 AND entry.attachment='' AND entry.attachment_unavailable=0
		AND i.send_status IN ('','sent','delivered','read')
		AND NOT EXISTS (SELECT 1 FROM most_item d WHERE d.relates_to=i.native_id AND d.conversation_id=c.id
			AND `+confirmedRedaction+`)`, key.chat, key.item, key.account, GlobalProfile, GlobalProfile).
		Scan(&conversationID, &itemID, &change.Network, &change.ChatKind, &change.ChatTitle, &change.Sender, &change.Timestamp,
			&change.FromMe, &change.Body, &archiveID, &sourceConversation, &sourceItem)
	if errors.Is(err, sql.ErrNoRows) {
		return tombstone, nil
	}
	if err != nil {
		return tombstone, err
	}
	conv, err := snapshot.ConversationLite(ctx, conversationID)
	if err != nil {
		return tombstone, err
	}
	if conv == nil || conv.ArchiveProfile != GlobalProfile || len(members.Claims(conv, true)) != 0 ||
		members.Assigned(ThreadIDOf(conv)) != "" || len(members.excluded[ThreadIDOf(conv)]) != 0 {
		return tombstone, nil
	}
	private, err := deviceSyncArchivePrivate(ctx, tx, conversationID, itemID, archiveID, sourceConversation, sourceItem)
	if err != nil || private {
		return tombstone, err
	}
	change.Removed = false
	change.ChatTitle = boundedDeviceSyncName(change.ChatTitle)
	change.Sender = boundedDeviceSyncName(change.Sender)
	if !validDeviceSyncChange(change) {
		return tombstone, nil
	}
	return change, nil
}

func deviceSyncArchivePrivate(ctx context.Context, tx *sql.Tx, conversationID, itemID int64, archiveID string,
	sourceConversation, sourceItem int64) (bool, error) {
	var private bool
	err := tx.QueryRowContext(ctx, `WITH archive_identities AS (
		SELECT identity_id FROM most_conversation_identity WHERE conversation_id=?
		UNION SELECT identity_id FROM most_item_identity WHERE item_id=?
	), source_identities AS (
		SELECT identity_source_id FROM most_current_archive_member WHERE archive_id=? AND conversation_source_id=?
		UNION SELECT identity_source_id FROM most_current_archive_participant WHERE archive_id=? AND item_source_id=?
	), keys AS (
		SELECT network,native_id FROM most_identity WHERE id IN (
			SELECT identity_id FROM archive_identities
			UNION SELECT identity_id FROM most_person_identity WHERE person_id IN (
				SELECT person_id FROM most_person_identity WHERE identity_id IN (SELECT identity_id FROM archive_identities)
			)
		)
		UNION SELECT network,native_id FROM most_current_archive_identity WHERE archive_id=?
			AND source_id IN (SELECT identity_source_id FROM source_identities)
	)
	SELECT EXISTS (SELECT 1 FROM keys k WHERE EXISTS (
		SELECT 1 FROM most_person_mark m WHERE m.network=k.network AND m.native_id=k.native_id AND m.mark IN ('hidden','blocked'))
		OR EXISTS (SELECT 1 FROM most_forgotten_identity f WHERE f.network=k.network AND f.native_id=k.native_id))`,
		conversationID, itemID, archiveID, sourceConversation, archiveID, sourceItem, archiveID).Scan(&private)
	return private, err
}
