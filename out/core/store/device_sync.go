package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const deviceSyncAccountPrefix = "device-sync:"
const macMessagesSyncAccount = "imessage:device"

const (
	deviceSyncMaxChanges   = 64
	deviceSyncSnapshotRows = 65_536
	deviceSyncBodyLimit    = 8192
	deviceSyncNameLimit    = 512
)

var ErrDeviceSyncCursor = errors.New("device sync history cursor does not match the saved stream")

// DeviceSyncBatch is a bounded page from the authenticated peer's history stream. The receiver
// commits its cursor with the changes. Sequences may have gaps when a newer entry supersedes one.
type DeviceSyncBatch struct {
	Generation string             `json:"generation"`
	After      int64              `json:"after"`
	Cursor     int64              `json:"cursor"`
	More       bool               `json:"more"`
	Changes    []DeviceSyncChange `json:"changes"`
	Progress   string             `json:"-"`
}

// DeviceSyncChange is the complete allowlist for a text item. Keys are scoped opaque hashes and
// cannot act as local provider identifiers. A tombstone contains only its keys.
type DeviceSyncChange struct {
	Sequence    int64  `json:"sequence"`
	Account     string `json:"account"`
	Chat        string `json:"chat"`
	Item        string `json:"item"`
	Network     string `json:"network,omitempty"`
	AccountName string `json:"account_name,omitempty"`
	ChatKind    string `json:"chat_kind,omitempty"`
	ChatTitle   string `json:"chat_title,omitempty"`
	Sender      string `json:"sender,omitempty"`
	Body        string `json:"body,omitempty"`
	Timestamp   int64  `json:"timestamp,omitempty"`
	FromMe      bool   `json:"from_me,omitempty"`
	Removed     bool   `json:"removed,omitempty"`
}

type deviceSyncKey struct {
	account, chat, item string
	seq                 int64
}

func deviceSyncHash(parts ...string) string {
	// JSON array framing prevents arbitrary provider values from altering field boundaries.
	raw, _ := json.Marshal(parts)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func deviceSyncAccountKey(generation, sourceAccount string) string {
	return deviceSyncHash(generation, "account", sourceAccount)
}

func deviceSyncProjectedAccountID(peer, generation, accountKey string) string {
	return deviceSyncAccountPrefix + deviceSyncHash(peer, generation, accountKey)
}

func deviceSyncChatKey(generation, sourceAccount, sourceChat string) string {
	return deviceSyncHash(generation, "chat", sourceAccount, sourceChat)
}

func deviceSyncProjectedChatID(peer, generation, accountKey, chatKey string) string {
	return "device-sync-chat/" + deviceSyncHash(peer, generation, accountKey, chatKey)
}

func deviceSyncItemKey(generation, sourceAccount, sourceChat, sourceItem string) string {
	return deviceSyncHash(generation, "item", sourceAccount, sourceChat, sourceItem)
}

func deviceSyncProjectedItemID(peer, generation, accountKey, chatKey, itemKey string) string {
	return "device-sync-item/" + deviceSyncHash(peer, generation, accountKey, chatKey, itemKey)
}

func deviceSyncHex(s string, length int) bool {
	if len(s) != length || s != strings.ToLower(s) {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func deviceSyncNetwork(network string) bool {
	switch network {
	case "imessage", "whatsapp", "telegram", "messenger", "instagram", "gmessages", "signal",
		"linkedin", "slack", "discord", "reddit", "x", "line", "googlechat", "matrix", "irc", "xmpp", "steam", "androidsms":
		return true
	default:
		return false
	}
}

// DeviceSyncExport captures a bounded snapshot of a durable stream. SQLite triggers journal
// committed item changes even while the paired receiver is disconnected.
func (s *Store) DeviceSyncExport(ctx context.Context, after int64, limit int) (DeviceSyncBatch, error) {
	return s.deviceSyncExport(ctx, after, limit, "", "", after)
}

func (s *Store) deviceSyncExport(ctx context.Context, after int64, limit int, account, generation string, peerAfter int64) (DeviceSyncBatch, error) {
	batch := DeviceSyncBatch{After: after, Cursor: after, Changes: []DeviceSyncChange{}}
	if after < 0 || peerAfter < 0 || peerAfter > after || limit < 1 || limit > deviceSyncMaxChanges {
		return batch, ErrDeviceSyncCursor
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return batch, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO most_device_sync_stream(id,generation,snapshot_through)
		VALUES (1,lower(hex(randomblob(16))),(SELECT coalesce(max(id),0) FROM most_item))`); err != nil {
		return batch, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE most_device_sync_stream SET rescan=0, snapshot_after=0,
		snapshot_through=(SELECT coalesce(max(id),0) FROM most_item) WHERE id=1 AND rescan=1
		AND snapshot_after>=snapshot_through`); err != nil {
		return batch, err
	}
	if err := scanDeviceSyncHistory(ctx, tx, peerAfter, limit); err != nil {
		return batch, err
	}
	var preparing bool
	if err = tx.QueryRowContext(ctx, `SELECT generation, snapshot_after<snapshot_through OR rescan=1
		FROM most_device_sync_stream WHERE id=1`).Scan(&batch.Generation, &preparing); err != nil {
		return batch, err
	}
	if generation != "" && generation != batch.Generation {
		return batch, ErrDeviceSyncCursor
	}
	query := `SELECT sequence,account_id,conversation_native,item_native FROM most_device_sync_journal WHERE sequence>?`
	args := []any{after}
	if account != "" {
		var highest int64
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(sequence),0) FROM most_device_sync_journal`).Scan(&highest); err != nil {
			return batch, err
		}
		if after > highest {
			return batch, ErrDeviceSyncCursor
		}
		query += ` AND account_id=?`
		args = append(args, account)
	}
	rows, err := tx.QueryContext(ctx, query+` ORDER BY sequence LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return batch, err
	}
	keys := make([]deviceSyncKey, 0, limit)
	for rows.Next() {
		if len(keys) == limit {
			batch.More = true
			break
		}
		var key deviceSyncKey
		if err = rows.Scan(&key.seq, &key.account, &key.chat, &key.item); err != nil {
			rows.Close()
			return batch, err
		}
		keys = append(keys, key)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return batch, err
	}
	if len(keys) != 0 {
		snapshot := &Store{readTx: tx}
		membership, err := snapshot.LoadMembership(ctx)
		if err != nil {
			return batch, err
		}
		for _, key := range keys {
			change, err := readDeviceSyncChange(ctx, tx, snapshot, membership, batch.Generation, key)
			if err != nil {
				return batch, err
			}
			batch.Changes = append(batch.Changes, change)
			batch.Cursor = key.seq
		}
		batch.More = batch.More || preparing
	}
	switch {
	case preparing:
		batch.Progress = "preparing"
	case batch.More:
		batch.Progress = "transferring"
	default:
		batch.Progress = "caught_up"
	}
	return batch, tx.Commit()
}

// Scan source metadata independently of the wire page size. Drain pending sequences before
// extending the snapshot so a rescan cannot move an outstanding entry behind newer entries.
func scanDeviceSyncHistory(ctx context.Context, tx *sql.Tx, after int64, limit int) error {
	var start, end, highest int64
	if err := tx.QueryRowContext(ctx, `SELECT snapshot_after,snapshot_through,
		(SELECT coalesce(max(sequence),0) FROM most_device_sync_journal)
		FROM most_device_sync_stream WHERE id=1`).Scan(&start, &end, &highest); err != nil {
		return err
	}
	if after > highest {
		return ErrDeviceSyncCursor
	}
	if after < highest || start >= end {
		return nil
	}
	var through int64
	if err := tx.QueryRowContext(ctx, `SELECT coalesce((
		SELECT id FROM most_item WHERE id>? AND id<=? ORDER BY id LIMIT 1 OFFSET ?
	),?)`, start, end, deviceSyncSnapshotRows-1, end).Scan(&through); err != nil {
		return err
	}

	// Start with the bounded rowid range and look up only basic candidate metadata.
	// Final eligibility remains with readDeviceSyncChange, including tombstones.
	rows, err := tx.QueryContext(ctx, `SELECT i.id,
		CASE WHEN imported.archive_chat_id IS NULL THEN i.account_id ELSE `+deviceSyncArchiveKeySQL+` END,
		c.native_id,i.native_id
		FROM most_item i NOT INDEXED
		CROSS JOIN most_conversation c ON c.id=i.conversation_id AND c.account_id=i.account_id
		LEFT JOIN most_account a ON a.id=i.account_id`+deviceSyncArchiveSourceSQL+`
		WHERE i.id>? AND i.id<=? AND i.kind='message' AND i.relation_type=''
		AND (((a.kind='chat' OR (a.kind='sms' AND a.id='androidsms:device' AND a.network='androidsms')) AND i.account_id NOT LIKE 'device-sync:%')
			OR (imported.profile_id=? AND `+deviceSyncArchiveNotPeerSQL+`))
		ORDER BY i.id LIMIT ?`, start, through, GlobalProfile, limit)
	if err != nil {
		return err
	}
	keys := make([]deviceSyncKey, 0, limit)
	var lastID int64
	for rows.Next() {
		var key deviceSyncKey
		if err := rows.Scan(&lastID, &key.account, &key.chat, &key.item); err != nil {
			rows.Close()
			return err
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(keys) == limit {
		through = lastID
	}
	for _, key := range keys {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO most_device_sync_journal(account_id,conversation_native,item_native)
			VALUES (?,?,?)`, key.account, key.chat, key.item); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE most_device_sync_stream SET snapshot_after=? WHERE id=1`, through)
	return err
}

func readDeviceSyncChange(ctx context.Context, tx *sql.Tx, snapshot *Store, members *Membership, generation string, key deviceSyncKey) (DeviceSyncChange, error) {
	tombstone := DeviceSyncChange{
		Sequence: key.seq,
		Account:  deviceSyncAccountKey(generation, key.account),
		Chat:     deviceSyncChatKey(generation, key.account, key.chat),
		Item:     deviceSyncItemKey(generation, key.account, key.chat, key.item),
		Removed:  true,
	}
	if strings.HasPrefix(key.account, deviceSyncArchivePrefix) {
		return readDeviceSyncArchiveChange(ctx, tx, snapshot, members, key, tombstone)
	}
	change := tombstone
	var conversationID int64
	var payload string
	var blocked bool
	err := tx.QueryRowContext(ctx, `SELECT c.id,a.network,a.remote_name,c.kind,c.title,
		coalesce(sender.display_name,''),i.ts,i.from_me,i.payload,EXISTS (
			SELECT 1 FROM most_identity person
			WHERE (person.id=i.sender_identity_id OR person.id IN (
				SELECT identity_id FROM most_conversation_identity WHERE conversation_id=c.id
				UNION SELECT identity_id FROM most_person_identity WHERE person_id=c.thread_person_id
				UNION SELECT alias.identity_id FROM most_person_identity member
					JOIN most_person_identity alias ON alias.person_id=member.person_id
					WHERE member.identity_id IN (
						SELECT identity_id FROM most_conversation_identity WHERE conversation_id=c.id
						UNION SELECT i.sender_identity_id
					)
			)) AND (EXISTS (SELECT 1 FROM most_person_mark m WHERE m.network=person.network AND m.native_id=person.native_id
				AND m.mark IN ('hidden','blocked'))
				OR EXISTS (SELECT 1 FROM most_forgotten_identity f WHERE f.network=person.network AND f.native_id=person.native_id))
		)
		FROM most_item i
		JOIN most_conversation c ON c.id=i.conversation_id AND c.account_id=i.account_id
		JOIN most_account a ON a.id=i.account_id AND (a.kind='chat' OR (a.kind='sms' AND a.id='androidsms:device' AND a.network='androidsms'))
		LEFT JOIN most_identity sender ON sender.id=i.sender_identity_id
		WHERE i.native_id=? AND c.native_id=? AND a.id=? AND i.kind='message' AND i.event_type='m.room.message'
			AND i.relation_type='' AND i.send_status IN ('','sent','delivered','read')
			AND i.blob_ref='' AND c.kind IN ('dm','group')
			AND c.archived=0 AND NOT EXISTS (SELECT 1 FROM most_request_chat WHERE conversation_id=c.id)
			AND NOT EXISTS (SELECT 1 FROM most_item d WHERE d.relates_to=i.native_id AND d.conversation_id=c.id
				AND `+confirmedRedaction+`)`, key.item, key.chat, key.account).
		Scan(&conversationID, &change.Network, &change.AccountName, &change.ChatKind, &change.ChatTitle,
			&change.Sender, &change.Timestamp, &change.FromMe, &payload, &blocked)
	if errors.Is(err, sql.ErrNoRows) {
		return tombstone, nil
	}
	if err != nil {
		return tombstone, err
	}
	if blocked || !deviceSyncNetwork(change.Network) {
		return tombstone, nil
	}
	conv, err := snapshot.ConversationLite(ctx, conversationID)
	if err != nil {
		return tombstone, err
	}
	if conv == nil || conv.ArchiveReadOnly || len(members.Claims(conv, true)) != 0 ||
		members.Assigned(ThreadIDOf(conv)) != "" || len(members.excluded[ThreadIDOf(conv)]) != 0 {
		return tombstone, nil
	}
	var edited string
	var blob string
	err = tx.QueryRowContext(ctx, `SELECT e.payload,e.blob_ref FROM most_item e
		WHERE +e.conversation_id=? AND e.relates_to=? AND e.relates_to<>'' AND e.relation_type='edit'
			AND e.send_status IN ('','sent','delivered','read')
			AND NOT EXISTS (SELECT 1 FROM most_item d WHERE d.relates_to=e.native_id AND d.conversation_id=e.conversation_id
				AND `+confirmedRedaction+`)
		ORDER BY e.ts DESC,e.id DESC LIMIT 1`, conversationID, key.item).Scan(&edited, &blob)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return tombstone, err
	}
	if err == nil {
		if blob != "" {
			return tombstone, nil
		}
		payload = edited
	}
	var message struct {
		Type                 string  `json:"msgtype"`
		Body                 string  `json:"body"`
		IMessageOriginalText *string `json:"imessage_original_text"`
	}
	if json.Unmarshal([]byte(payload), &message) != nil || message.Type != "m.text" {
		return tombstone, nil
	}
	if change.Network == "imessage" {
		if key.account == macMessagesSyncAccount && message.IMessageOriginalText != nil {
			message.Body = *message.IMessageOriginalText
		} else if strings.HasPrefix(message.Body, "Attachments: ") || strings.Contains(message.Body, "\nAttachments: ") {
			return tombstone, nil
		}
		if strings.TrimSpace(message.Body) == "" {
			return tombstone, nil
		}
	}
	change.Removed = false
	change.Body = message.Body
	change.ChatTitle = boundedDeviceSyncName(change.ChatTitle)
	change.AccountName = boundedDeviceSyncName(change.AccountName)
	change.Sender = boundedDeviceSyncName(change.Sender)
	if !validDeviceSyncChange(change) {
		return tombstone, nil
	}
	return change, nil
}

// RepairIMessageCaption changes only a still-exact legacy native Messages row.
// The existing payload trigger journals an update and replay matches no row.
func (s *Store) RepairIMessageCaption(ctx context.Context, chat, native string, timestamp int64, fromMe bool, rendered, original string) error {
	if strings.TrimSpace(original) == "" || len(original) > deviceSyncBodyLimit || !utf8.ValidString(original) {
		return nil
	}
	legacy, err := json.Marshal(map[string]string{"body": rendered, "msgtype": "m.text"})
	if err != nil {
		return err
	}
	typed, err := json.Marshal(map[string]string{"body": rendered, "msgtype": "m.text", "imessage_original_text": original})
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE most_item SET payload = ?
		WHERE account_id = ? AND native_id = ? AND ts = ? AND from_me = ?
			AND kind = 'message' AND event_type = 'm.room.message' AND relation_type = ''
			AND blob_ref = '' AND payload = ? AND summary = ?
			AND EXISTS (SELECT 1 FROM most_conversation c WHERE c.id = most_item.conversation_id
				AND c.native_id = ? AND c.account_id = most_item.account_id)`,
		string(typed), macMessagesSyncAccount, native, timestamp, fromMe, string(legacy), rendered, chat)
	return err
}

func boundedDeviceSyncName(s string) string {
	if len(s) <= deviceSyncNameLimit && utf8.ValidString(s) {
		return s
	}
	return ""
}

func validDeviceSyncChange(c DeviceSyncChange) bool {
	if !deviceSyncHex(c.Account, 64) || !deviceSyncHex(c.Chat, 64) || !deviceSyncHex(c.Item, 64) {
		return false
	}
	if c.Removed {
		return c.Network == "" && c.AccountName == "" && c.ChatKind == "" && c.ChatTitle == "" &&
			c.Sender == "" && c.Body == "" && c.Timestamp == 0 && !c.FromMe
	}
	return deviceSyncNetwork(c.Network) && (c.ChatKind == "dm" || c.ChatKind == "group") &&
		c.Timestamp > 0 && c.Timestamp <= 253402300799999 &&
		len(c.Body) > 0 && len(c.Body) <= deviceSyncBodyLimit && utf8.ValidString(c.Body) &&
		boundedDeviceSyncName(c.AccountName) == c.AccountName && boundedDeviceSyncName(c.ChatTitle) == c.ChatTitle &&
		boundedDeviceSyncName(c.Sender) == c.Sender
}

// DeviceSyncCursor reads the last durable acknowledgement for one verified source device.
func (s *Store) DeviceSyncCursor(ctx context.Context, peerID string) (int64, error) {
	var cursor int64
	err := s.queryer().QueryRowContext(ctx, `SELECT cursor FROM most_device_sync_peer WHERE id=?`, peerID).Scan(&cursor)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return cursor, err
}

func validDeviceSyncPeer(peerID string) bool {
	return peerID != "" && len(peerID) <= 256 && utf8.ValidString(peerID)
}

// DeviceSyncApply accepts a page only from the transport's verified peer. The immutable peer
// namespace never aliases a native Account or another peer's rows. No ingress hooks run here.
func (s *Store) DeviceSyncApply(ctx context.Context, peerID string, batch DeviceSyncBatch) error {
	if !validDeviceSyncPeer(peerID) || !deviceSyncHex(batch.Generation, 32) || batch.After < 0 ||
		batch.Cursor < batch.After || len(batch.Changes) > deviceSyncMaxChanges {
		return ErrDeviceSyncCursor
	}
	last := batch.After
	for _, change := range batch.Changes {
		if change.Sequence <= last || change.Sequence > batch.Cursor || !validDeviceSyncChange(change) {
			return ErrDeviceSyncCursor
		}
		last = change.Sequence
	}
	if last != batch.Cursor || (batch.More && last == batch.After) {
		return ErrDeviceSyncCursor
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO most_device_sync_peer(id) VALUES (?)`, peerID); err != nil {
		return err
	}
	var generation string
	var cursor int64
	if err := tx.QueryRowContext(ctx, `SELECT generation,cursor FROM most_device_sync_peer WHERE id=?`, peerID).Scan(&generation, &cursor); err != nil {
		return err
	}
	if generation != "" && generation != batch.Generation {
		return ErrDeviceSyncCursor
	}
	if generation != "" && batch.Cursor <= cursor {
		return nil
	}
	if batch.After != cursor {
		return ErrDeviceSyncCursor
	}
	if len(batch.Changes) != 0 {
		scoped, err := readDeviceSyncAccountCheckpoints(ctx, tx, peerID, batch.Generation, cursor)
		if err != nil {
			return err
		}
		early, err := deviceSyncLiveSMSSequences(ctx, tx, peerID, cursor)
		if err != nil {
			return err
		}
		for _, change := range batch.Changes {
			if scoped[change.Account].Cursor >= change.Sequence {
				continue
			}
			if len(early) != 0 {
				_, _, item := deviceSyncProjectionIDs(peerID, batch.Generation, change)
				if early[item] > change.Sequence {
					continue
				}
			}
			if err := applyDeviceSyncChange(ctx, tx, peerID, batch.Generation, change); err != nil {
				return err
			}
		}
		if err := advanceDeviceSyncAccountCheckpoints(ctx, tx, peerID, batch.Generation, batch.Cursor, scoped); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE most_device_sync_peer SET generation=?,cursor=? WHERE id=?`,
		batch.Generation, batch.Cursor, peerID); err != nil {
		return err
	}
	return tx.Commit()
}

func deviceSyncProjectionIDs(peerID, generation string, change DeviceSyncChange) (account, chat, item string) {
	return deviceSyncProjectedAccountID(peerID, generation, change.Account),
		deviceSyncProjectedChatID(peerID, generation, change.Account, change.Chat),
		deviceSyncProjectedItemID(peerID, generation, change.Account, change.Chat, change.Item)
}

func applyDeviceSyncChange(ctx context.Context, tx *sql.Tx, peerID, generation string, change DeviceSyncChange) error {
	account, chat, item := deviceSyncProjectionIDs(peerID, generation, change)
	if change.Removed {
		result, err := tx.ExecContext(ctx, `DELETE FROM most_item WHERE native_id=? AND account_id=?
			AND conversation_id IN (SELECT id FROM most_conversation WHERE native_id=? AND account_id=?)`, item, account, chat, account)
		if err != nil {
			return err
		}
		if affected, err := result.RowsAffected(); err != nil || affected == 0 {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE most_conversation SET last_activity_ts=coalesce((
			SELECT max(ts) FROM most_item WHERE conversation_id=most_conversation.id),0)
			WHERE native_id=? AND account_id=?`, chat, account)
		return err
	}
	timestamp := now()
	if _, err := tx.ExecContext(ctx, `INSERT INTO most_account(id,kind,network,remote_name,created_ts,updated_ts)
		VALUES (?,'chat',?,?,?,?) ON CONFLICT(id) DO NOTHING`, account, change.Network, change.AccountName, timestamp, timestamp); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO most_device_sync_account(account_id,peer_id)
		SELECT id,? FROM most_account WHERE id=? AND network=? AND bridge_id IS NULL AND login_id IS NULL
		ON CONFLICT(account_id) DO NOTHING`, peerID, account, change.Network); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE most_account SET remote_name=?,updated_ts=? WHERE id=? AND network=?
		AND EXISTS (SELECT 1 FROM most_device_sync_account WHERE account_id=most_account.id AND peer_id=?)`,
		change.AccountName, timestamp, account, change.Network, peerID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrDeviceSyncCursor
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO most_conversation(account_id,native_id,kind,title,thread_kind)
		VALUES (?,?,?,?,'group') ON CONFLICT(native_id) DO NOTHING`, account, chat, change.ChatKind, change.ChatTitle); err != nil {
		return err
	}
	var convID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM most_conversation WHERE native_id=? AND account_id=?`, chat, account).
		Scan(&convID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO most_device_sync_chat(conversation_id,account_id)
		VALUES (?,?) ON CONFLICT(conversation_id) DO NOTHING`, convID, account); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]string{"msgtype": "m.text", "body": change.Body, "archive_sender": change.Sender})
	if _, err := tx.ExecContext(ctx, `INSERT INTO most_item(
		account_id,conversation_id,kind,native_id,event_type,from_me,ts,summary,payload)
		VALUES (?,?,'message',?,'m.room.message',?,?,?,?)
		ON CONFLICT(native_id) DO UPDATE SET from_me=excluded.from_me, ts=excluded.ts,
			summary=excluded.summary,payload=excluded.payload
		WHERE most_item.account_id=excluded.account_id AND most_item.conversation_id=excluded.conversation_id`,
		account, convID, item, change.FromMe, change.Timestamp, change.Body, string(payload)); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE most_conversation SET title=?,kind=?,last_activity_ts=coalesce((
		SELECT max(ts) FROM most_item WHERE conversation_id=most_conversation.id),0)
		WHERE id=? AND account_id=?`, change.ChatTitle, change.ChatKind, convID, account)
	return err
}

// DeviceSyncSetPeerState records the name and reachability from one history check.
func (s *Store) DeviceSyncSetPeerState(ctx context.Context, peerID, name string, connected bool) error {
	if !validDeviceSyncPeer(peerID) || boundedDeviceSyncName(name) != name {
		return ErrDeviceSyncCursor
	}
	var contact int64
	if connected {
		contact = now()
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO most_device_sync_peer(id,name,last_contact) VALUES (?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name,last_contact=excluded.last_contact
		WHERE most_device_sync_peer.name<>excluded.name OR most_device_sync_peer.last_contact<>excluded.last_contact`,
		peerID, name, contact)
	return err
}

// ListDeviceSyncAccounts serves only the account inventory. Provider code uses ListAccounts and
// GetAccount, which cannot resolve these read-only sources as local listeners or write routes.
func (s *Store) ListDeviceSyncAccounts(ctx context.Context) ([]*Account, error) {
	rows, err := s.queryer().QueryContext(ctx, `SELECT a.id,a.kind,a.network,a.remote_name,a.created_ts,a.updated_ts,p.id,p.name,p.generation,
		CASE WHEN p.last_contact>? THEN 'CONNECTED' ELSE 'DISCONNECTED' END
		FROM most_device_sync_account d JOIN most_account a ON a.id=d.account_id
		JOIN most_device_sync_peer p ON p.id=d.peer_id ORDER BY a.created_ts,a.id`,
		time.Now().Add(-3*time.Minute).UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var accounts []*Account
	for rows.Next() {
		var account Account
		if err := rows.Scan(&account.ID, &account.Kind, &account.Network, &account.RemoteName, &account.CreatedTS,
			&account.UpdatedTS, &account.PeerDeviceID, &account.PeerDeviceName, &account.peerGeneration, &account.State); err != nil {
			return nil, err
		}
		accounts = append(accounts, &account)
	}
	return accounts, rows.Err()
}
