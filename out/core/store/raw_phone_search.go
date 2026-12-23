package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode"

	"github.com/nyaruka/phonenumbers"

	"most/core/knowledge"
)

const rawPhoneSearchKey = "raw_contact_phone_search_v1"
const rawPhoneSearchPage = 128

type rawPhoneSearchCursor struct {
	After, Through int64
	Started, Ready bool
}

func localRawPhoneAccount(network, nativeID string) string {
	if (network == "androidcontacts" || network == "maccontacts") && strings.HasPrefix(nativeID, "device/") {
		return network + ":device"
	}
	return ""
}

// RawPhoneSearchDigits returns a literal lookup key for an unqualified local card number.
func RawPhoneSearchDigits(number string) string {
	if len(number) > 80 {
		return ""
	}
	for _, r := range number {
		if !unicode.IsDigit(r) && !unicode.IsSpace(r) && !strings.ContainsRune("().-\u2010\u2011\u2012\u2013\u2014", r) {
			return ""
		}
	}
	digits := phonenumbers.NormalizeDigitsOnly(number)
	if len(digits) < 7 || len(digits) > 15 || strings.HasPrefix(digits, "00") {
		return ""
	}
	return digits
}

func replaceRawPhoneSearch(ctx context.Context, tx *sql.Tx, identity int64, account string, phones []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM most_contact_raw_phone_search WHERE identity_id = ?`, identity); err != nil {
		return err
	}
	if account == "" {
		return nil
	}
	for _, number := range phones {
		if digits := RawPhoneSearchDigits(number); digits != "" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO most_contact_raw_phone_search (identity_id, account_id, digits)
				VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, identity, account, digits); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) setRawContactPhones(ctx context.Context, id int64, phones []string) (bool, error) {
	// Most syncs see unchanged number lists. Keep that path read-only.
	current, err := s.IdentityRawPhones(ctx, id)
	if err != nil || slices.Equal(current, phones) {
		return false, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var network, nativeID string
	if err := tx.QueryRowContext(ctx, `SELECT network, native_id FROM most_identity WHERE id = ?`, id).Scan(&network, &nativeID); err != nil {
		return false, err
	}
	if len(phones) == 0 {
		_, err = tx.ExecContext(ctx, `UPDATE most_identity SET extra = json_remove(extra, '$.raw_phones') WHERE id = ? AND json_valid(extra)`, id)
	} else {
		data, encodeErr := json.Marshal(phones)
		if encodeErr != nil {
			return false, encodeErr
		}
		_, err = tx.ExecContext(ctx, `UPDATE most_identity SET extra = json_set(CASE WHEN json_valid(extra) THEN extra ELSE '{}' END, '$.raw_phones', json(?)) WHERE id = ?`, string(data), id)
	}
	if err != nil {
		return false, err
	}
	if err := replaceRawPhoneSearch(ctx, tx, id, localRawPhoneAccount(network, nativeID), phones); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	s.identityChanged(id)
	return true, nil
}

func readRawPhoneSearchCursor(ctx context.Context, q readQueryer) (rawPhoneSearchCursor, error) {
	var cursor rawPhoneSearchCursor
	var data string
	err := q.QueryRowContext(ctx, `SELECT value FROM most_meta WHERE key = ?`, rawPhoneSearchKey).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return cursor, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(data), &cursor)
	}
	return cursor, err
}

func (s *Store) RawPhoneSearchReady(ctx context.Context) (bool, error) {
	cursor, err := readRawPhoneSearchCursor(ctx, s.queryer())
	return cursor.Ready, err
}

// RepairRawPhoneSearchBatch indexes one page of existing identities with its committed cursor.
// The regular raw-phone writer already handles IDs added or edited during the backfill.
func (s *Store) RepairRawPhoneSearchBatch(ctx context.Context) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	cursor, err := readRawPhoneSearchCursor(ctx, tx)
	if err != nil || cursor.Ready {
		return cursor.Ready, err
	}
	if !cursor.Started {
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), 0) FROM most_identity`).Scan(&cursor.Through); err != nil {
			return false, err
		}
		cursor.Started = true
	}
	type rawContact struct {
		id      int64
		account string
		phones  []string
	}
	var contacts []rawContact
	rows, err := tx.QueryContext(ctx, `SELECT id, network, native_id,
		CASE WHEN network IN ('androidcontacts', 'maccontacts') AND json_valid(extra)
			THEN COALESCE(json_extract(extra, '$.raw_phones'), '') ELSE '' END
		FROM most_identity WHERE id > ? AND id <= ? ORDER BY id LIMIT ?`, cursor.After, cursor.Through, rawPhoneSearchPage)
	if err != nil {
		return false, err
	}
	count := 0
	for rows.Next() {
		var id int64
		var network, nativeID, data string
		if err := rows.Scan(&id, &network, &nativeID, &data); err != nil {
			rows.Close()
			return false, err
		}
		cursor.After = id
		count++
		account := localRawPhoneAccount(network, nativeID)
		if data != "" && account != "" {
			var phones []string
			if json.Unmarshal([]byte(data), &phones) == nil && len(phones) > 0 {
				contacts = append(contacts, rawContact{id, account, phones})
			}
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return false, err
	}
	for _, contact := range contacts {
		if err := replaceRawPhoneSearch(ctx, tx, contact.id, contact.account, contact.phones); err != nil {
			return false, err
		}
	}
	cursor.Ready = count < rawPhoneSearchPage || cursor.After == cursor.Through
	data, err := json.Marshal(cursor)
	if err != nil {
		return false, err
	}
	if err := setMeta(ctx, tx, rawPhoneSearchKey, string(data)); err != nil {
		return false, err
	}
	return cursor.Ready, tx.Commit()
}

// RawPhoneSearchIdentities returns literal matches from exact local address books in this scope.
// The lookup uses the digits index. Raw content is present only in the offline backfill above.
func (s *Store) RawPhoneSearchIdentities(ctx context.Context, digits, profile string, rail HubFilter, limit int) (map[int64]bool, error) {
	if digits == "" || RawPhoneSearchDigits(digits) != digits {
		return nil, nil
	}
	snap, done, err := s.readSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	owners, err := snap.accountPeopleOwners(ctx, knowledge.AccountPeopleQuery{
		ProfileID: profile, Networks: rail.Networks, AccountIDs: rail.AccountIDs,
	}, nil)
	if err != nil {
		return nil, err
	}
	var accounts []string
	for _, account := range []string{"androidcontacts:device", "maccontacts:device"} {
		if owners[account] == account {
			accounts = append(accounts, account)
		}
	}
	if len(accounts) == 0 {
		return nil, nil
	}
	data, err := json.Marshal(accounts)
	if err != nil {
		return nil, err
	}
	rows, err := snap.queryer().QueryContext(ctx, `SELECT p.identity_id FROM most_contact_raw_phone_search p
		JOIN most_identity i ON i.id = p.identity_id AND p.account_id = i.network || ':device' AND i.native_id LIKE 'device/%'
		JOIN most_account a ON a.id = p.account_id AND a.network = i.network AND a.kind = 'contacts' AND a.state = 'CONNECTED'
		WHERE p.digits = ? AND p.account_id IN (SELECT value FROM json_each(?))
		ORDER BY p.identity_id LIMIT ?`, digits, string(data), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	matches := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		matches[id] = true
	}
	return matches, rows.Err()
}
