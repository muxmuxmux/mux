package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// most_search_posting describes the message and transcript rows that belong in most_fts.
// It keeps the indexed field separate from the original message and any retained deletion data.
const searchPostingView = `
CREATE VIEW most_search_item AS
	SELECT it.id, it.native_id,
		CASE WHEN it.event_type = 'm.room.message' THEN COALESCE((
			SELECT e.summary FROM most_item e INDEXED BY most_item_relates_idx
			WHERE e.relates_to <> '' AND e.relates_to = it.native_id AND e.conversation_id = it.conversation_id
				AND e.relation_type = 'edit' AND e.send_status IN ('', 'sent', 'delivered', 'read')
				AND NOT EXISTS (SELECT 1 FROM most_item d WHERE d.relates_to = e.native_id
					AND d.conversation_id = e.conversation_id AND ` + confirmedRedaction + `)
			ORDER BY e.ts DESC, e.id DESC LIMIT 1), it.summary)
		ELSE it.summary END AS summary
	FROM most_item it JOIN most_conversation c ON c.id = it.conversation_id
	WHERE ` + searchableItemSQL + ` AND it.kind <> 'story' AND c.kind <> 'story_feed';
CREATE VIEW most_search_posting AS
SELECT id*2 AS posting_id, summary AS text, 'item' AS kind, id AS ref FROM most_search_item WHERE summary <> ''
UNION ALL
SELECT 4611686018427387904 + it.id, t.text, 'transcript', it.id
FROM most_search_item it JOIN most_item_text t ON t.item_native_id = it.native_id
WHERE t.kind = 'transcript' AND t.text <> '';
`

func affectedSearchItems(row string) string {
	return `SELECT ` + row + `.id AS id WHERE ` + row + `.relation_type = ''
		UNION SELECT base.id FROM most_item base
		WHERE base.native_id = ` + row + `.relates_to AND base.conversation_id = ` + row + `.conversation_id
			AND ` + row + `.relation_type IN ('edit', 'redaction') AND base.relation_type = ''
		UNION SELECT base.id FROM most_item e JOIN most_item base ON base.native_id = e.relates_to
			AND base.conversation_id = e.conversation_id
		WHERE e.native_id = ` + row + `.relates_to AND e.conversation_id = ` + row + `.conversation_id
			AND e.relation_type = 'edit' AND ` + row + `.relation_type = 'redaction' AND base.relation_type = ''`
}

func transcriptSearchItems(nativeIDs string) string {
	return `SELECT id FROM most_item WHERE native_id IN (` + nativeIDs + `)`
}

func updateSearchPostings(items string, transcriptOnly bool) string {
	postingIDs := `SELECT 4611686018427387904 + id FROM (` + items + `)`
	filter := `ref IN (` + items + `)`
	if transcriptOnly {
		filter += ` AND kind = 'transcript'`
	} else {
		postingIDs += ` UNION ALL SELECT 2 * id FROM (` + items + `)`
	}
	return `DELETE FROM most_fts WHERE rowid IN (` + postingIDs + `);
` +
		`INSERT INTO most_fts(rowid, text, kind, ref)
		SELECT posting_id, text, kind, ref FROM most_search_posting p WHERE ` + filter + ";\n"
}

var messageSearchSchema = searchPostingView + `
DROP TRIGGER most_item_fts_ai;
DROP TRIGGER most_item_fts_au;
DROP TRIGGER most_item_fts_ad;
DROP TRIGGER most_item_transcript_fts_ad;
DROP TRIGGER most_item_text_fts_ai;
DROP TRIGGER most_item_text_fts_au;
DROP TRIGGER most_item_text_fts_ad;
CREATE TRIGGER most_item_fts_ai AFTER INSERT ON most_item
WHEN new.relation_type IN ('', 'edit', 'redaction') BEGIN
` + updateSearchPostings(affectedSearchItems("new"), false) + `END;
CREATE TRIGGER most_item_fts_au AFTER UPDATE OF id, conversation_id, kind, native_id, event_type, ts,
summary, relation_type, relates_to, send_status ON most_item
WHEN (new.relation_type IN ('', 'edit', 'redaction') OR old.relation_type IN ('', 'edit', 'redaction'))
	AND (new.id <> old.id OR new.conversation_id <> old.conversation_id OR new.kind <> old.kind
		OR new.native_id <> old.native_id OR new.event_type <> old.event_type OR new.summary <> old.summary
		OR new.relation_type <> old.relation_type OR new.relates_to <> old.relates_to
		OR (new.relation_type IN ('edit', 'redaction') AND (new.ts <> old.ts
			OR (new.send_status IN ('', 'sent', 'delivered', 'read')) <> (old.send_status IN ('', 'sent', 'delivered', 'read'))))) BEGIN
` + updateSearchPostings(affectedSearchItems("new")+` UNION `+affectedSearchItems("old"), false) + `END;
CREATE TRIGGER most_item_fts_ad AFTER DELETE ON most_item WHEN old.relation_type IN ('', 'edit', 'redaction') BEGIN
` + updateSearchPostings(affectedSearchItems("old"), false) + `END;
CREATE TRIGGER most_item_text_fts_ai AFTER INSERT ON most_item_text WHEN new.kind = 'transcript' BEGIN
` + updateSearchPostings(transcriptSearchItems(`SELECT new.item_native_id`), true) + `END;
CREATE TRIGGER most_item_text_fts_au AFTER UPDATE OF item_native_id, kind, text ON most_item_text
WHEN (new.kind = 'transcript' OR old.kind = 'transcript')
	AND (new.item_native_id <> old.item_native_id OR new.kind <> old.kind OR new.text <> old.text) BEGIN
` + updateSearchPostings(transcriptSearchItems(`SELECT new.item_native_id UNION SELECT old.item_native_id`), true) + `END;
CREATE TRIGGER most_item_text_fts_ad AFTER DELETE ON most_item_text WHEN old.kind = 'transcript' BEGIN
` + updateSearchPostings(transcriptSearchItems(`SELECT old.item_native_id`), true) + `END;
CREATE TRIGGER most_search_story_au AFTER UPDATE OF kind ON most_conversation
WHEN (new.kind = 'story_feed') <> (old.kind = 'story_feed') BEGIN
` + updateSearchPostings(`SELECT id FROM most_item WHERE conversation_id = new.id`, false) + `END;
`

const searchIndexKey = "message_search_index_v1"

// The view used by the live triggers is a compound query. Comparing each FTS row against that
// view leaves SQLite free to scan the message corpus while holding the write transaction. Select
// the source rows by primary key first, then compare postings against only that materialized page.
const searchRepairPage = `WITH page(id) AS MATERIALIZED (SELECT value FROM json_each(?1)), `
const searchRepairExpected = `
	items AS MATERIALIZED (
		SELECT id, native_id, summary FROM most_search_item WHERE id IN (SELECT id FROM source_ids)
	),
	expected(posting_id, text, kind, ref) AS MATERIALIZED (
		SELECT id * 2, summary, 'item', id FROM items WHERE summary <> ''
		UNION ALL
		SELECT 4611686018427387904 + item.id, t.text, 'transcript', item.id
		FROM items item CROSS JOIN most_item_text t
		WHERE t.item_native_id = item.native_id AND t.kind = 'transcript' AND t.text <> ''
	)
`
const searchRepairMatches = `p.ref = most_fts.ref AND p.posting_id = most_fts.rowid
	AND p.text = most_fts.text AND p.kind = most_fts.kind`
const searchRepairByItem = searchRepairPage + `source_ids(id) AS (SELECT id FROM page), ` + searchRepairExpected
const pruneSearchItems = searchRepairByItem + `DELETE FROM most_fts
	WHERE rowid IN (SELECT 2 * id FROM page UNION ALL SELECT 4611686018427387904 + id FROM page)
	AND NOT EXISTS (SELECT 1 FROM expected p WHERE ` + searchRepairMatches + `)`
const fillSearchItems = searchRepairByItem + `INSERT INTO most_fts(rowid, text, kind, ref)
	SELECT posting_id, text, kind, ref FROM expected p
	WHERE NOT EXISTS (SELECT 1 FROM most_fts f WHERE f.rowid = p.posting_id)`
const pruneSearchPostings = searchRepairPage + `source_ids(id) AS MATERIALIZED (
	SELECT ref FROM most_fts WHERE rowid IN (SELECT id FROM page) AND kind IN ('item', 'transcript')
), ` + searchRepairExpected + `DELETE FROM most_fts WHERE rowid IN (SELECT id FROM page)
	AND kind IN ('item', 'transcript') AND NOT EXISTS (SELECT 1 FROM expected p WHERE ` + searchRepairMatches + `)`

// SearchIndexStatus reports a repair's committed progress. Triggers keep live writes indexed
// during the repair, so the search stays usable even while Remaining is true.
type SearchIndexStatus struct {
	State     string `json:"state"`
	Scanned   int64  `json:"scanned"`
	Remaining bool   `json:"remaining"`
}

type searchIndexCursor struct {
	Phase   string
	After   int64
	Through int64
	Scanned int64
}

func (p searchIndexCursor) status() SearchIndexStatus {
	if p.Phase == "ready" {
		return SearchIndexStatus{State: "ready", Scanned: p.Scanned}
	}
	return SearchIndexStatus{State: "checking", Scanned: p.Scanned, Remaining: true}
}

func readSearchIndexCursor(ctx context.Context, db readQueryer) (searchIndexCursor, error) {
	var cursor searchIndexCursor
	var raw string
	err := db.QueryRowContext(ctx, `SELECT value FROM most_meta WHERE key = ?`, searchIndexKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return cursor, nil
	}
	if err != nil {
		return cursor, err
	}
	err = json.Unmarshal([]byte(raw), &cursor)
	return cursor, err
}

func saveSearchIndexCursor(ctx context.Context, tx *sql.Tx, cursor searchIndexCursor) error {
	raw, err := json.Marshal(cursor)
	if err != nil {
		return err
	}
	return setMeta(ctx, tx, searchIndexKey, string(raw))
}

func (s *Store) SearchIndexStatus(ctx context.Context) (SearchIndexStatus, error) {
	p, err := readSearchIndexCursor(ctx, s.queryer())
	return p.status(), err
}

// ScheduleSearchIndexRepair starts a fresh pass if the current one is complete.
func (s *Store) ScheduleSearchIndexRepair(ctx context.Context) (SearchIndexStatus, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return SearchIndexStatus{}, err
	}
	defer tx.Rollback()
	p, err := readSearchIndexCursor(ctx, tx)
	if err != nil || p.Phase != "ready" {
		return p.status(), err
	}
	p = searchIndexCursor{}
	if err = saveSearchIndexCursor(ctx, tx, p); err != nil {
		return p.status(), err
	}
	return p.status(), tx.Commit()
}

// RepairSearchIndexBatch checks one small page and saves its cursor in the same transaction.
func (s *Store) RepairSearchIndexBatch(ctx context.Context) (SearchIndexStatus, error) {
	const batchSize = 128
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return SearchIndexStatus{}, err
	}
	defer tx.Rollback()
	p, err := readSearchIndexCursor(ctx, tx)
	if err != nil || p.Phase == "ready" {
		return p.status(), err
	}
	if p.Phase == "" {
		p.Phase = "items"
		if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), 0) FROM most_item`).Scan(&p.Through); err != nil {
			return p.status(), err
		}
	}
	query := `SELECT id FROM most_item WHERE id > ? AND id <= ? ORDER BY id LIMIT ?`
	if p.Phase == "postings" {
		query = `SELECT rowid FROM most_fts WHERE rowid > ? AND rowid <= ? ORDER BY rowid LIMIT ?`
	}
	ids, err := searchIndexPage(ctx, tx, query, p.After, p.Through, batchSize)
	if err != nil {
		return p.status(), err
	}
	if len(ids) > 0 {
		raw, err := json.Marshal(ids)
		if err != nil {
			return p.status(), err
		}
		if p.Phase == "items" {
			// Execute the two statements separately. Both reference the same selected IDs.
			for _, statement := range []string{pruneSearchItems, fillSearchItems} {
				if _, err = tx.ExecContext(ctx, statement, string(raw)); err != nil {
					return p.status(), err
				}
			}
		} else if _, err = tx.ExecContext(ctx, pruneSearchPostings, string(raw)); err != nil {
			return p.status(), err
		}
		p.After = ids[len(ids)-1]
		p.Scanned += int64(len(ids))
	}
	if len(ids) < batchSize && p.Phase == "items" {
		p.Phase, p.After = "postings", 0
		if err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT rowid FROM most_fts ORDER BY rowid DESC LIMIT 1), 0)`).Scan(&p.Through); err != nil {
			return p.status(), err
		}
	} else if len(ids) < batchSize {
		p.Phase = "ready"
	}
	if err = saveSearchIndexCursor(ctx, tx, p); err != nil {
		return p.status(), err
	}
	return p.status(), tx.Commit()
}

func searchIndexPage(ctx context.Context, tx *sql.Tx, query string, after, through int64, count int) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, query, after, through, count)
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
