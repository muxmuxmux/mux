package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type PersonHistoryBoundary struct{ TS, ID int64 }

// OldestPersonHistoryItem returns the exact local chat frontier in timeline order.
func (s *Store) OldestPersonHistoryItem(ctx context.Context, conversation int64) (PersonHistoryBoundary, error) {
	return readPersonHistoryBoundary(s.queryer().QueryRowContext(ctx, `SELECT ts,id FROM most_item
		WHERE conversation_id=? AND relation_type='' ORDER BY ts,id LIMIT 1`, conversation))
}

// OldestPersonMailHistory uses live scoped conversations only, without archive or group rows.
func (s *Store) OldestPersonMailHistory(ctx context.Context, person int64, profile, account string) (PersonHistoryBoundary, error) {
	scope, err := s.PersonMultiSendScope(ctx, person, profile)
	if err != nil {
		return PersonHistoryBoundary{}, err
	}
	ids := make([]int64, 0, len(scope))
	for id := range scope {
		ids = append(ids, id)
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return PersonHistoryBoundary{}, err
	}
	// The unary plus keeps the account index out: the person's conversations are the smaller read.
	return readPersonHistoryBoundary(s.queryer().QueryRowContext(ctx, `SELECT ts,id FROM most_item
		WHERE +account_id=? AND conversation_id IN (SELECT value FROM json_each(?))
		AND kind='email' AND relation_type='' ORDER BY ts,id LIMIT 1`, account, string(encoded)))
}

func readPersonHistoryBoundary(row *sql.Row) (PersonHistoryBoundary, error) {
	var b PersonHistoryBoundary
	err := row.Scan(&b.TS, &b.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return b, nil
	}
	return b, err
}

// ComparePersonHistoryState stores one scoped successful check or retry marker.
func (s *Store) ComparePersonHistoryState(ctx context.Context, account, key, previous, value, profile string) (bool, error) {
	result, err := s.DB.ExecContext(ctx, `INSERT INTO most_source_state(account_id,key,value)
		SELECT ?,?,? WHERE COALESCE(NULLIF((SELECT value FROM most_pref WHERE scope='' AND key='profile.active'),''),'global')=?
		AND COALESCE((SELECT value FROM most_source_state WHERE account_id=? AND key=?),'')=?
		ON CONFLICT(account_id,key) DO UPDATE SET value=excluded.value`, account, key, value, profile, account, key, previous)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}
