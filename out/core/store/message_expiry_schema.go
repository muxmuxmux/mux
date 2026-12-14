package store

// Use the same saved deadline for each accepted item, including any later status update.
// The original message timestamp distinguishes newly sent messages from older history pages.
const scheduleMessageExpiry = `
 INSERT INTO most_message_expiry (item_id, expires_ms)
 SELECT new.id, CAST(unixepoch('subsec') * 1000 AS INTEGER) + p.duration_ms
 FROM most_message_expiry_policy p JOIN most_conversation c
   ON c.account_id = p.account_id AND c.native_id = p.conversation_native_id
 WHERE c.id = new.conversation_id AND c.account_id = new.account_id
   AND p.duration_ms > 0 AND new.ts >= p.effective_since_ms
 ON CONFLICT (item_id) DO NOTHING;
`

const messageExpirySchema = `
CREATE TABLE most_message_expiry_policy (
 account_id TEXT NOT NULL,
 conversation_native_id TEXT NOT NULL,
 duration_ms INTEGER NOT NULL CHECK (duration_ms IN (3600000, 86400000, 604800000, 2592000000)),
 effective_since_ms INTEGER NOT NULL,
 PRIMARY KEY (account_id, conversation_native_id)
);
CREATE TABLE most_message_expiry (
 item_id INTEGER PRIMARY KEY REFERENCES most_item(id) ON DELETE CASCADE,
 expires_ms INTEGER NOT NULL
);
CREATE INDEX most_message_expiry_due ON most_message_expiry (expires_ms, item_id);
CREATE TABLE most_expired_message (
 account_id TEXT NOT NULL,
 conversation_native_id TEXT NOT NULL,
 native_id TEXT NOT NULL,
 PRIMARY KEY (account_id, conversation_native_id, native_id)
);
CREATE TRIGGER most_message_expiry_insert AFTER INSERT ON most_item
 WHEN new.kind IN ('message', 'pending') AND new.relation_type = '' AND new.send_status IN ('', 'sent', 'delivered', 'read')
 BEGIN ` + scheduleMessageExpiry + ` END;
CREATE TRIGGER most_message_expiry_accept AFTER UPDATE OF send_status ON most_item
 WHEN new.kind IN ('message', 'pending') AND new.relation_type = ''
   AND new.send_status IN ('', 'sent', 'delivered', 'read') AND old.send_status NOT IN ('', 'sent', 'delivered', 'read')
 BEGIN ` + scheduleMessageExpiry + ` END;
CREATE TRIGGER most_expired_message_replay BEFORE INSERT ON most_item
 WHEN EXISTS (
   SELECT 1 FROM most_expired_message x JOIN most_conversation c
   ON x.account_id = new.account_id AND x.conversation_native_id = c.native_id
   WHERE c.id = new.conversation_id AND c.account_id = new.account_id
     AND x.native_id IN (new.native_id, new.relates_to)
 )
 BEGIN SELECT RAISE(IGNORE); END;
CREATE TRIGGER most_expired_message_no_text BEFORE INSERT ON most_item_text
 WHEN NOT EXISTS (SELECT 1 FROM most_item it WHERE it.native_id = new.item_native_id)
   AND EXISTS (SELECT 1 FROM most_expired_message x WHERE x.native_id = new.item_native_id)
 BEGIN SELECT RAISE(IGNORE); END;
`
