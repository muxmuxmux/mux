package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	statusMediaGrace        = 48 * time.Hour
	statusMediaDryRunMarker = "story-media-dry-run"
)

var statusBlobHash = regexp.MustCompile(`(?i)[a-f0-9]{64}`)

type statusMediaReport struct {
	Candidates, Referenced, Unreferenced, Unclassified int
	UnreferencedBytes                                  int64
}

func (c *Core) reportExpiredStatusMedia() {
	info, err := os.Lstat(filepath.Join(c.cfg.DataDir, statusMediaDryRunMarker))
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	report, err := scanExpiredStatusMedia(ctx, c.readDB, c.cfg.DataDir, c.now())
	if err != nil {
		// SQLite and filesystem errors can include private paths or identifiers.
		c.log.Warn().Msg("WhatsApp Status media dry run incomplete")
		return
	}
	c.log.Info().Int("candidates", report.Candidates).Int("referenced", report.Referenced).
		Int("no_visible_reference", report.Unreferenced).Int("unclassified", report.Unclassified).
		Int64("no_visible_reference_bytes", report.UnreferencedBytes).Msg("WhatsApp Status media dry run")
}

func scanExpiredStatusMedia(ctx context.Context, main *sql.DB, dataDir string, now time.Time) (statusMediaReport, error) {
	var report statusMediaReport
	tx, err := main.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return report, err
	}
	defer tx.Rollback()
	expiredRows, blobs, err := expiredStatusBlobCandidates(ctx, tx, dataDir, now)
	if err != nil || len(blobs) == 0 {
		return report, err
	}
	report.Candidates = len(blobs)
	mark := func(value string) {
		for _, hash := range statusBlobHash.FindAllString(value, -1) {
			delete(blobs, strings.ToLower(hash))
		}
	}
	opaque, err := scanStatusMediaReferences(ctx, tx, expiredRows, mark)
	if err != nil {
		return report, err
	}
	report.Unclassified += opaque
	opaque, err = scanOtherStatusMediaStores(ctx, dataDir, mark)
	if err != nil {
		return report, err
	}
	report.Unclassified += opaque
	report.Referenced = report.Candidates - len(blobs)
	report.Unreferenced = len(blobs)
	for _, size := range blobs {
		report.UnreferencedBytes += size
	}
	return report, nil
}

func expiredStatusBlobCandidates(ctx context.Context, tx *sql.Tx, dataDir string, now time.Time) (map[int64]string, map[string]int64, error) {
	root, err := os.OpenRoot(filepath.Join(dataDir, "blobs"))
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	rows, err := tx.QueryContext(ctx, `
		SELECT item.id, item.blob_ref
		FROM most_item AS item
		JOIN most_conversation AS feed ON feed.id = item.conversation_id AND feed.kind = 'story_feed'
		JOIN most_account AS account ON account.id = feed.account_id AND account.network = 'whatsapp'
		LEFT JOIN most_item AS original ON item.relation_type = 'edit' AND original.native_id = item.relates_to
		    AND original.conversation_id = item.conversation_id AND original.account_id = item.account_id
		    AND original.sender_identity_id = item.sender_identity_id AND original.kind = 'story'
		    AND original.relation_type = ''
		WHERE item.account_id = account.id AND item.kind = 'story' AND item.blob_ref <> ''
		  AND (item.relation_type = '' OR original.id IS NOT NULL)
		  AND COALESCE(original.ts, item.ts) BETWEEN 1 AND ?`,
		now.Add(-24*time.Hour-statusMediaGrace).UnixMilli())
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	expiredRows := make(map[int64]string)
	blobs := make(map[string]int64)
	for rows.Next() {
		var id int64
		var hash string
		if err := rows.Scan(&id, &hash); err != nil {
			return nil, nil, err
		}
		if len(hash) != 64 || hash != strings.ToLower(hash) || !statusBlobHash.MatchString(hash) {
			continue
		}
		info, err := root.Lstat(filepath.Join(hash[:2], hash))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if info.Mode().IsRegular() && !info.ModTime().After(now.Add(-statusMediaGrace)) {
			expiredRows[id] = hash
			blobs[hash] = info.Size()
		}
	}
	return expiredRows, blobs, rows.Err()
}

func scanStatusMediaReferences(ctx context.Context, tx *sql.Tx, expiredRows map[int64]string, mark func(string)) (int, error) {
	tables, err := tx.QueryContext(ctx, `SELECT name, type FROM pragma_table_list
		WHERE schema='main' AND type IN ('table','virtual') AND name NOT LIKE 'sqlite\_%' ESCAPE '\'`)
	if err != nil {
		return 0, err
	}
	var names []string
	opaque := 0
	for tables.Next() {
		var name, kind string
		if err := tables.Scan(&name, &kind); err != nil {
			tables.Close()
			return 0, err
		}
		if kind == "table" {
			names = append(names, name)
		} else if name != "most_fts" && name != "most_identity_fts" {
			opaque++
		}
	}
	err = tables.Err()
	tables.Close()
	if err != nil {
		return 0, err
	}
	for _, name := range names {
		count, err := scanStatusMediaTable(ctx, tx, name, expiredRows, mark)
		if err != nil {
			return 0, err
		}
		opaque += count
	}
	return opaque, nil
}

func scanStatusMediaTable(ctx context.Context, tx *sql.Tx, table string, expiredRows map[int64]string, mark func(string)) (int, error) {
	name := `"` + strings.ReplaceAll(table, `"`, `""`) + `"`
	rows, err := tx.QueryContext(ctx, "SELECT * FROM "+name)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return 0, err
	}
	values, dest := make([]any, len(columns)), make([]any, len(columns))
	idIndex := -1
	for i, column := range columns {
		dest[i] = &values[i]
		if table == "most_item" && column == "id" {
			idIndex = i
		}
	}
	opaque := 0
	for rows.Next() {
		if err = rows.Scan(dest...); err != nil {
			return 0, err
		}
		var expiredHash string
		if idIndex >= 0 {
			if id, ok := values[idIndex].(int64); ok {
				expiredHash = expiredRows[id]
			}
		}
		for i, value := range values {
			switch v := value.(type) {
			case string:
				if expiredHash != "" {
					switch columns[i] {
					case "blob_ref":
						continue
					case "payload":
						for _, hash := range statusBlobHash.FindAllString(v, -1) {
							if !strings.EqualFold(hash, expiredHash) {
								mark(hash)
							}
						}
						v = stripExpiredStatusMediaURL(v, expiredHash)
					}
				}
				mark(v)
			case []byte:
				if len(v) != 0 {
					opaque++
					mark(string(v))
				}
			}
		}
	}
	return opaque, rows.Err()
}

func stripExpiredStatusMediaURL(payload, hash string) string {
	var content map[string]json.RawMessage
	if json.Unmarshal([]byte(payload), &content) != nil {
		return payload
	}
	url := "mxc://most.local/" + hash
	removed := 0
	remove := func(fields map[string]json.RawMessage) {
		var value string
		if json.Unmarshal(fields["url"], &value) == nil && value == url {
			delete(fields, "url")
			removed++
		}
	}
	remove(content)
	if raw, ok := content["m.new_content"]; ok {
		var edited map[string]json.RawMessage
		if json.Unmarshal(raw, &edited) == nil {
			remove(edited)
			content["m.new_content"], _ = json.Marshal(edited)
		}
	}
	scrubbed, err := json.Marshal(content)
	if err != nil || strings.Count(strings.ToLower(payload), hash)-strings.Count(strings.ToLower(string(scrubbed)), hash) > removed {
		return payload
	}
	return string(scrubbed)
}

func scanOtherStatusMediaStores(ctx context.Context, dataDir string, mark func(string)) (int, error) {
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return 0, err
	}
	var opaque int
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		switch entry.Name() {
		case "most.db", "most.db-wal", "most.db-shm", "graph.db-wal", "graph.db-shm",
			"blobs", "cache", "logs", "host.lock", "core.lock", statusMediaDryRunMarker:
			if entry.Type()&os.ModeSymlink != 0 {
				opaque++
			}
		case "graph.db":
			if entry.Type().IsRegular() {
				count, err := scanStatusGraphDB(ctx, filepath.Join(dataDir, entry.Name()), mark)
				if err != nil {
					return 0, err
				}
				opaque += count
			} else {
				opaque++
			}
		case "settings.json":
			info, err := entry.Info()
			if err != nil {
				return 0, err
			}
			if !info.Mode().IsRegular() || info.Size() > 1<<20 {
				opaque++
				continue
			}
			data, err := os.ReadFile(filepath.Join(dataDir, entry.Name()))
			if err != nil {
				return 0, err
			}
			mark(string(data))
			if !json.Valid(data) {
				opaque++
			}
		default:
			opaque++
		}
	}
	return opaque, nil
}

func scanStatusGraphDB(ctx context.Context, path string, mark func(string)) (int, error) {
	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_query_only=true"}).String()
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	return scanStatusMediaReferences(ctx, tx, nil, mark)
}
