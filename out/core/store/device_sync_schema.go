package store

// The source journal stores a key and the most recent sequence for each changed item. The
// source Store remains the only copy containing its contents. The receiver owns an independent
// cursor and projected rows. Everything uses the existing Store transaction boundary.
var deviceSyncSchema = `
CREATE TABLE most_device_sync_stream (
	id INTEGER PRIMARY KEY CHECK (id=1),
	generation TEXT NOT NULL,
	snapshot_after INTEGER NOT NULL DEFAULT 0,
	snapshot_through INTEGER NOT NULL,
	rescan INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE most_device_sync_journal (
	sequence INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id TEXT NOT NULL,
	conversation_native TEXT NOT NULL,
	item_native TEXT NOT NULL,
	UNIQUE (account_id, conversation_native, item_native)
);
CREATE TABLE most_device_sync_peer (
	id TEXT PRIMARY KEY,
	generation TEXT NOT NULL DEFAULT '',
	cursor INTEGER NOT NULL DEFAULT 0,
	name TEXT NOT NULL DEFAULT '',
	last_contact INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE most_device_sync_account (
	account_id TEXT PRIMARY KEY REFERENCES most_account(id) ON DELETE CASCADE,
	peer_id TEXT NOT NULL REFERENCES most_device_sync_peer(id)
);
CREATE INDEX most_device_sync_account_peer ON most_device_sync_account(peer_id);
CREATE TABLE most_device_sync_chat (
	conversation_id INTEGER PRIMARY KEY REFERENCES most_conversation(id) ON DELETE CASCADE,
	account_id TEXT NOT NULL REFERENCES most_device_sync_account(account_id) ON DELETE CASCADE
);
CREATE INDEX most_device_sync_chat_account ON most_device_sync_chat(account_id);
` + deviceSyncItemTrigger("ai", "AFTER INSERT ON", "new", affectedSearchItems("new")) +
	deviceSyncItemTrigger("au", "AFTER UPDATE OF id, account_id, conversation_id, kind, native_id, event_type, sender_identity_id, from_me, ts, summary, payload, blob_ref, relation_type, relates_to, send_status ON", "new",
		affectedSearchItems("old")+" UNION "+affectedSearchItems("new")) +
	deviceSyncItemTrigger("ad", "BEFORE DELETE ON", "old", affectedSearchItems("old")) + `
CREATE TRIGGER most_device_sync_item_au_old AFTER UPDATE OF account_id,conversation_id,native_id,kind,relation_type ON most_item
WHEN EXISTS (SELECT 1 FROM most_device_sync_stream) AND old.account_id NOT LIKE 'device-sync:%'
	AND old.kind='message' AND old.relation_type='' AND
	(old.account_id<>new.account_id OR old.conversation_id<>new.conversation_id OR old.native_id<>new.native_id
		OR old.kind<>new.kind OR old.relation_type<>new.relation_type) BEGIN
	INSERT OR REPLACE INTO most_device_sync_journal(account_id,conversation_native,item_native)
	SELECT old.account_id,c.native_id,old.native_id FROM most_conversation c
	JOIN most_account a ON a.id=c.account_id AND a.kind='chat'
	WHERE c.id=old.conversation_id AND c.account_id=old.account_id;
END;
CREATE TRIGGER most_device_sync_conversation_bd BEFORE DELETE ON most_conversation
WHEN EXISTS (SELECT 1 FROM most_device_sync_stream) AND old.account_id NOT LIKE 'device-sync:%' BEGIN
	INSERT OR REPLACE INTO most_device_sync_journal(account_id, conversation_native, item_native)
	SELECT old.account_id, old.native_id, native_id FROM most_item
	WHERE conversation_id=old.id AND account_id=old.account_id AND kind='message' AND relation_type='';
END;
CREATE TRIGGER most_device_sync_conversation_au AFTER UPDATE OF title, kind, archived, thread_kind, thread_person_id, thread_group_id ON most_conversation
WHEN old.account_id NOT LIKE 'device-sync:%' AND (new.title<>old.title OR new.kind<>old.kind OR new.archived<>old.archived OR new.thread_kind<>old.thread_kind
	OR new.thread_person_id IS NOT old.thread_person_id OR new.thread_group_id IS NOT old.thread_group_id) BEGIN
	UPDATE most_device_sync_stream SET rescan=1 WHERE id=1;
END;
CREATE TRIGGER most_device_sync_account_au AFTER UPDATE OF remote_name ON most_account
WHEN old.id NOT LIKE 'device-sync:%' AND new.remote_name<>old.remote_name BEGIN
	UPDATE most_device_sync_stream SET rescan=1 WHERE id=1;
END;
` + deviceSyncRescanTriggers("most_profile_member") +
	deviceSyncRescanTriggers("most_person_mark") + deviceSyncRescanTriggers("most_forgotten_identity") +
	deviceSyncRescanTriggers("most_request_chat")

func deviceSyncItemTrigger(name, event, row, affected string) string {
	return deviceSyncItemTriggerForAccount(name, event, row, affected, "a.kind='chat'", "")
}

func deviceSyncItemTriggerForAccount(name, event, row, affected, account, when string) string {
	return `
CREATE TRIGGER most_device_sync_item_` + name + " " + event + ` most_item
WHEN ` + when + `EXISTS (SELECT 1 FROM most_device_sync_stream) AND ` + row + `.account_id NOT LIKE 'device-sync:%'
	AND ` + row + `.relation_type IN ('', 'edit', 'redaction') BEGIN
	INSERT OR REPLACE INTO most_device_sync_journal(account_id, conversation_native, item_native)
	SELECT it.account_id, c.native_id, it.native_id FROM most_item it
	JOIN most_conversation c ON c.id=it.conversation_id AND c.account_id=it.account_id
	JOIN most_account a ON a.id=it.account_id
	WHERE it.id IN (` + affected + `) AND it.kind='message' AND it.relation_type='' AND ` + account + `
		AND it.account_id NOT LIKE 'device-sync:%';
END;
`
}

const deviceSyncNativeSMSAccount = "a.kind='sms' AND a.id='androidsms:device' AND a.network='androidsms'"

var deviceSyncNativeSMSSchema = deviceSyncItemTriggerForAccount("sms_ai", "AFTER INSERT ON", "new",
	affectedSearchItems("new"), deviceSyncNativeSMSAccount, "new.account_id='androidsms:device' AND ") +
	deviceSyncItemTriggerForAccount("sms_au", "AFTER UPDATE OF id, account_id, conversation_id, kind, native_id, event_type, sender_identity_id, from_me, ts, summary, payload, blob_ref, relation_type, relates_to, send_status ON",
		"new", affectedSearchItems("old")+" UNION "+affectedSearchItems("new"), deviceSyncNativeSMSAccount, "new.account_id='androidsms:device' AND ") +
	deviceSyncItemTriggerForAccount("sms_ad", "BEFORE DELETE ON", "old", affectedSearchItems("old"), deviceSyncNativeSMSAccount, "old.account_id='androidsms:device' AND ") + `
CREATE TRIGGER most_device_sync_sms_au_old AFTER UPDATE OF account_id,conversation_id,native_id,kind,relation_type ON most_item
WHEN EXISTS (SELECT 1 FROM most_device_sync_stream) AND old.account_id='androidsms:device'
	AND old.kind='message' AND old.relation_type='' AND
	(old.account_id<>new.account_id OR old.conversation_id<>new.conversation_id OR old.native_id<>new.native_id
		OR old.kind<>new.kind OR old.relation_type<>new.relation_type) BEGIN
	INSERT OR REPLACE INTO most_device_sync_journal(account_id,conversation_native,item_native)
	SELECT old.account_id,c.native_id,old.native_id FROM most_conversation c
	WHERE c.id=old.conversation_id AND c.account_id=old.account_id;
END;
INSERT OR IGNORE INTO most_device_sync_journal(account_id,conversation_native,item_native)
SELECT i.account_id,c.native_id,i.native_id FROM most_item i
JOIN most_conversation c ON c.id=i.conversation_id AND c.account_id=i.account_id
JOIN most_account a ON a.id=i.account_id AND ` + deviceSyncNativeSMSAccount + `
WHERE i.kind='message' AND i.relation_type='' AND EXISTS (SELECT 1 FROM most_device_sync_stream);
CREATE TABLE most_device_sync_live_sms (
	peer_id TEXT NOT NULL REFERENCES most_device_sync_peer(id) ON DELETE CASCADE,
	item_native TEXT NOT NULL,
	sequence INTEGER NOT NULL,
	seen_ts INTEGER NOT NULL,
	code_offered INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (peer_id, item_native)
);
CREATE INDEX most_device_sync_live_sms_seen ON most_device_sync_live_sms(seen_ts);
`

func deviceSyncRescanTriggers(table string) string {
	return `
CREATE TRIGGER most_device_sync_` + table + `_ai AFTER INSERT ON ` + table + ` BEGIN
	UPDATE most_device_sync_stream SET rescan=1 WHERE id=1;
END;
CREATE TRIGGER most_device_sync_` + table + `_au AFTER UPDATE ON ` + table + ` BEGIN
	UPDATE most_device_sync_stream SET rescan=1 WHERE id=1;
END;
CREATE TRIGGER most_device_sync_` + table + `_ad AFTER DELETE ON ` + table + ` BEGIN
	UPDATE most_device_sync_stream SET rescan=1 WHERE id=1;
END;
`
}
