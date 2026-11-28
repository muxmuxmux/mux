package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
)

const (
	providerSnapshot = "snapshot"
	providerPartial  = "partial"
	providerDelta    = "delta"
	providerPageSize = 50
)

// Provider facts use stable predicates and value types, independent of provider names and columns.
var providerFactTypes = map[string]string{
	"contact.name":          "text",
	"contact.profile_url":   "url",
	"contact.email":         "email",
	"employment.company":    "text",
	"employment.title":      "text",
	"connection.date":       "date",
	"relationship.kind":     "text",
	"message.conversation":  "source_key",
	"history.occurred_at":   "instant",
	"history.from_url":      "url",
	"history.to_url":        "url",
	"request.direction":     "text",
	"request.actionability": "text",
}

type ProviderFact struct {
	Predicate string `json:"predicate"`
	ValueType string `json:"value_type"`
	Value     string `json:"value"`
}

type ProviderRecord struct {
	NativeKey      string         `json:"native_key"`
	Kind           string         `json:"kind"`
	IdentityID     *int64         `json:"identity_id,omitempty"`
	ArchiveOrdinal *int           `json:"archive_ordinal,omitempty"`
	Revision       int64          `json:"revision,omitempty"`
	Facts          []ProviderFact `json:"facts"`
}

func (r *ProviderRecord) addFact(predicate, value string) {
	if value != "" {
		r.Facts = append(r.Facts, ProviderFact{Predicate: predicate, Value: value, ValueType: providerFactTypes[predicate]})
	}
}

type providerBatch struct {
	accountID, collection, scope, coverage, cursor string
	schemaVersion                                  int
	records                                        []ProviderRecord
}

// applyProviderBatch is part of the transaction that writes the provider's canonical rows. A
// non-snapshot batch replaces only the records it carries. Each input record contains the full
// typed evidence for that record, even when the stream itself is only partly covered.
func applyProviderBatch(ctx context.Context, tx *sql.Tx, batch providerBatch) error {
	seen := make(map[string]struct{}, len(batch.records))
	for _, record := range batch.records {
		if record.NativeKey == "" || record.Kind == "" {
			return errors.New("a provider record has no source identity")
		}
		if _, duplicate := seen[record.NativeKey]; duplicate {
			return errors.New("a provider batch contains a duplicate source identity")
		}
		seen[record.NativeKey] = struct{}{}
		for _, fact := range record.Facts {
			if fact.ValueType == "" || providerFactTypes[fact.Predicate] != fact.ValueType || fact.Value == "" {
				return errors.New("a provider fact does not match its predicate type")
			}
		}
	}
	var streamID, revision int64
	err := tx.QueryRowContext(ctx, `INSERT INTO most_provider_stream
		(account_id,collection,scope,schema_version,revision,coverage,cursor,accepted,committed_ts)
		VALUES (?,?,?,?,1,?,?,?,?) ON CONFLICT (account_id,collection,scope) DO UPDATE SET
		schema_version=excluded.schema_version, revision=revision+1, coverage=excluded.coverage,
		cursor=excluded.cursor, accepted=excluded.accepted, committed_ts=excluded.committed_ts
		RETURNING id,revision`, batch.accountID, batch.collection, batch.scope, batch.schemaVersion,
		batch.coverage, batch.cursor, len(batch.records), now()).Scan(&streamID, &revision)
	if err != nil {
		return err
	}
	// Limit each JSON value so a large import does not take a second unbounded serialization.
	for records := range slices.Chunk(batch.records, 256) {
		if err = applyProviderRecords(ctx, tx, streamID, revision, records); err != nil {
			return err
		}
	}
	if batch.coverage == providerSnapshot {
		_, err = tx.ExecContext(ctx, `DELETE FROM most_provider_record WHERE stream_id=? AND revision<>?`, streamID, revision)
	}
	return err
}

func applyProviderRecords(ctx context.Context, tx *sql.Tx, streamID, revision int64, records []ProviderRecord) error {
	data, err := json.Marshal(records)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO most_provider_record
		(stream_id,native_key,kind,identity_id,archive_ordinal,revision)
		SELECT ?,value->>'native_key',value->>'kind',value->>'identity_id',value->>'archive_ordinal',?
		FROM json_each(?) WHERE true ON CONFLICT (stream_id,native_key) DO UPDATE SET
		kind=excluded.kind, identity_id=excluded.identity_id, archive_ordinal=excluded.archive_ordinal,
		revision=excluded.revision`, streamID, revision, string(data)); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM most_provider_fact WHERE stream_id=? AND native_key IN
		(SELECT value->>'native_key' FROM json_each(?))`, streamID, string(data)); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO most_provider_fact (stream_id,native_key,predicate,value_type,value)
		SELECT ?, record.value->>'native_key', fact.value->>'predicate', fact.value->>'value_type', fact.value->>'value'
		FROM json_each(?) record JOIN json_each(record.value->'facts') fact WHERE fact.type='object'
		ON CONFLICT DO NOTHING`, streamID, string(data))
	return err
}

type ProviderCoverage struct {
	AccountID     string `json:"account_id"`
	Collection    string `json:"collection"`
	Scope         string `json:"scope"`
	SchemaVersion int    `json:"schema_version"`
	Revision      int64  `json:"revision"`
	Coverage      string `json:"coverage"`
	Accepted      int    `json:"accepted"`
	Records       int    `json:"records"`
	Identities    int    `json:"identities"`
	People        int    `json:"people"`
	CommittedTS   int64  `json:"committed_ts"`
}

// ProviderSourceCoverage exposes counts from one read snapshot; a graph render limit never
// changes them. Accounts outside the requested profile do not contribute evidence or counts.
func (s *Store) ProviderSourceCoverage(ctx context.Context, profileID, accountID string) ([]ProviderCoverage, error) {
	snapshot, closeSnapshot, err := s.readSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	defer closeSnapshot()
	accounts, all, err := snapshot.ProfileAccounts(ctx, profileID)
	if err != nil {
		return nil, err
	}
	accountIDs := make([]string, 0, len(accounts))
	for id := range accounts {
		accountIDs = append(accountIDs, id)
	}
	allowed, _ := json.Marshal(accountIDs)
	rows, err := snapshot.queryer().QueryContext(ctx, `SELECT p.account_id,p.collection,p.scope,p.schema_version,
		p.revision,p.coverage,p.accepted,p.committed_ts,COUNT(DISTINCT r.native_key),
		COUNT(DISTINCT r.identity_id),COUNT(DISTINCT pi.person_id)
		FROM most_provider_stream p LEFT JOIN most_provider_record r ON r.stream_id=p.id
		LEFT JOIN most_person_identity pi ON pi.identity_id=r.identity_id
		WHERE (?='' OR p.account_id=?) AND (? OR p.account_id IN (SELECT value FROM json_each(?)))
		GROUP BY p.id ORDER BY p.account_id,p.collection,p.scope`, accountID, accountID, all, string(allowed))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []ProviderCoverage{}
	for rows.Next() {
		var coverage ProviderCoverage
		if err = rows.Scan(&coverage.AccountID, &coverage.Collection, &coverage.Scope, &coverage.SchemaVersion,
			&coverage.Revision, &coverage.Coverage, &coverage.Accepted, &coverage.CommittedTS, &coverage.Records,
			&coverage.Identities, &coverage.People); err != nil {
			return nil, err
		}
		result = append(result, coverage)
	}
	return result, rows.Err()
}

type ProviderRecordPage struct {
	Revision int64            `json:"revision"`
	Records  []ProviderRecord `json:"records"`
	Next     string           `json:"next,omitempty"`
}

type providerRecordCursor struct {
	Stream  int64  `json:"s"`
	Rev     int64  `json:"r"`
	LastKey string `json:"k"`
}

func (s *Store) ProviderSourceRecords(ctx context.Context, profileID, accountID, collection, scope, after string, limit int) (ProviderRecordPage, error) {
	page := ProviderRecordPage{Records: []ProviderRecord{}}
	if accountID == "" || collection == "" {
		return page, errors.New("a provider account and collection are required")
	}
	if limit < 0 || limit > 200 {
		return page, errors.New("provider record limits must be between 1 and 200")
	}
	if limit == 0 {
		limit = providerPageSize
	}
	snapshot, closeSnapshot, err := s.readSnapshot(ctx)
	if err != nil {
		return page, err
	}
	defer closeSnapshot()
	accounts, all, err := snapshot.ProfileAccounts(ctx, profileID)
	if err != nil || !all && !accounts[accountID] {
		return page, err
	}
	var streamID int64
	q := snapshot.queryer()
	err = q.QueryRowContext(ctx, `SELECT id,revision FROM most_provider_stream WHERE account_id=? AND collection=? AND scope=?`,
		accountID, collection, scope).Scan(&streamID, &page.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return page, nil
	}
	if err != nil {
		return page, err
	}
	var cursor providerRecordCursor
	if after != "" {
		raw, decodeErr := base64.RawURLEncoding.DecodeString(after)
		if decodeErr != nil || json.Unmarshal(raw, &cursor) != nil || cursor.Stream != streamID || cursor.Rev != page.Revision || cursor.LastKey == "" {
			return page, errors.New("provider records changed; start a new page")
		}
	}
	rows, err := q.QueryContext(ctx, `WITH selected AS (
		SELECT native_key,kind,identity_id,archive_ordinal,revision FROM most_provider_record
		WHERE stream_id=? AND native_key>? ORDER BY native_key LIMIT ?
	) SELECT r.native_key,r.kind,r.identity_id,r.archive_ordinal,r.revision,
		COALESCE(f.predicate,''),COALESCE(f.value_type,''),COALESCE(f.value,'')
		FROM selected r LEFT JOIN most_provider_fact f ON f.stream_id=? AND f.native_key=r.native_key
		ORDER BY r.native_key,f.predicate,f.value`, streamID, cursor.LastKey, limit+1, streamID)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var record ProviderRecord
		var fact ProviderFact
		if err = rows.Scan(&record.NativeKey, &record.Kind, &record.IdentityID, &record.ArchiveOrdinal, &record.Revision,
			&fact.Predicate, &fact.ValueType, &fact.Value); err != nil {
			return page, err
		}
		if len(page.Records) == 0 || page.Records[len(page.Records)-1].NativeKey != record.NativeKey {
			if len(page.Records) == limit {
				next := providerRecordCursor{Stream: streamID, Rev: page.Revision, LastKey: page.Records[len(page.Records)-1].NativeKey}
				data, _ := json.Marshal(next)
				page.Next = base64.RawURLEncoding.EncodeToString(data)
				break
			}
			record.Facts = []ProviderFact{}
			page.Records = append(page.Records, record)
		}
		if fact.Predicate != "" {
			current := &page.Records[len(page.Records)-1]
			current.Facts = append(current.Facts, fact)
		}
	}
	return page, rows.Err()
}

func providerInstant(timestamp int64) string {
	return strconv.FormatInt(timestamp, 10)
}
