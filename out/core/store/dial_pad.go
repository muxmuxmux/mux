package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"most/core/knowledge"
)

// DialNumber is a callable row from saved contacts or phone call history.
type DialNumber struct {
	PersonID int64  `json:"person_id,omitempty"`
	Name     string `json:"name"`
	Number   string `json:"number"`
}

const dialPadConcealed = `
	SELECT 1 FROM most_person_identity marked
	JOIN most_identity mi ON mi.id = marked.identity_id
	JOIN most_person_mark m ON m.network = mi.network AND m.native_id = mi.native_id
	WHERE marked.person_id = p.id
`

// DialContactNumbers reads only callable saved keys and the original strings of local phone
// cards. Account evidence is checked for the exact identity that holds the number.
func (s *Store) DialContactNumbers(ctx context.Context, profile string, deviceContacts bool) ([]DialNumber, error) {
	out := []DialNumber{}
	snap, done, err := s.readSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	owners, err := snap.accountPeopleOwners(ctx, knowledge.AccountPeopleQuery{ProfileID: profile}, []string{PhoneHistoryNetwork})
	if err != nil {
		return nil, err
	}
	if !deviceContacts {
		delete(owners, "androidcontacts:device")
		delete(owners, FileImportAccountID("androidcontacts:device"))
	}
	if len(owners) == 0 {
		return out, nil
	}
	rawOwners, err := json.Marshal(owners)
	if err != nil {
		return nil, err
	}
	rows, err := snap.queryer().QueryContext(ctx, `
		WITH stored_phone AS (
			SELECT identity_id, value AS number FROM most_identity_key WHERE type = 'phone'
			UNION ALL
			SELECT i.id, phone.value FROM most_identity i
			JOIN json_each(CASE WHEN json_valid(i.extra) THEN i.extra ELSE '{}' END, '$.raw_phones') phone ON phone.type = 'text'
			WHERE i.network IN ('androidcontacts', 'maccontacts', 'qrcontacts')
		)
		SELECT DISTINCT p.id, COALESCE(NULLIF(i.display_name, ''), stored_phone.number),
			stored_phone.number
		FROM stored_phone
		JOIN most_identity i ON i.id = stored_phone.identity_id
		JOIN most_person_identity pi ON pi.identity_id = i.id
		JOIN most_person p ON p.id = pi.person_id
		WHERE p.is_self = 0 AND i.network NOT IN ('androidcalllog', 'androidsms')
		AND (i.network <> 'androidcontacts' OR ?)
		AND EXISTS (
			SELECT 1 FROM most_identity_source src
			JOIN json_each(?) owner ON owner.key = src.account_id
			JOIN most_account a ON a.id = owner.value
			WHERE src.identity_id = i.id AND src.origin IN ('chat', 'directory', 'card', 'email')
			AND NOT (a.network = 'androidcontacts' AND a.state = 'CONTACTS_OFF')
		)
		AND NOT EXISTS (`+dialPadConcealed+`)
		ORDER BY 2 COLLATE NOCASE, 1, 3
	`, deviceContacts, string(rawOwners))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var number DialNumber
		if err := rows.Scan(&number.PersonID, &number.Name, &number.Number); err != nil {
			return nil, err
		}
		if dialPadNumber(number.Number) {
			out = append(out, number)
		}
	}
	return out, rows.Err()
}

// RecentDialNumbers uses the latest retained call for each call-log conversation. Looking up the
// newest item by conversation uses most_item_conversation_ts_idx even after a recent call is deleted.
func (s *Store) RecentDialNumbers(ctx context.Context, profile string, limit int) ([]DialNumber, error) {
	out := []DialNumber{}
	snap, done, err := s.readSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	members, err := snap.LoadMembership(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := snap.queryer().QueryContext(ctx, `
		SELECT c.id, c.native_id, c.title, c.thread_kind, c.thread_person_id
		FROM most_account a JOIN most_conversation c ON c.account_id = a.id
		JOIN most_item it ON it.id = (
			SELECT i.id FROM most_item i
			WHERE i.conversation_id = c.id AND i.kind = 'call' AND i.relation_type = ''
			AND CASE WHEN json_valid(i.payload) THEN
				COALESCE(json_extract(i.payload, '$."most.call_android_presentation"'), 0) IN (0, 1)
			ELSE 1 END
			ORDER BY i.ts DESC, i.id DESC LIMIT 1
		)
		LEFT JOIN most_person p ON p.id = COALESCE(c.thread_person_id, (
			SELECT pi.person_id FROM most_conversation_identity ci
			JOIN most_person_identity pi ON pi.identity_id = ci.identity_id
			WHERE ci.conversation_id = c.id ORDER BY pi.person_id LIMIT 1
		))
		WHERE a.id = ? AND a.state <> 'ACCESS_OFF' AND c.native_id <> 'androidcalllog/private' AND NOT EXISTS (`+dialPadConcealed+`)
		ORDER BY it.ts DESC, it.id DESC
	`, PhoneHistoryAccount)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for len(out) < limit && rows.Next() {
		c := Conversation{AccountID: PhoneHistoryAccount, Network: PhoneHistoryNetwork}
		var personID sql.NullInt64
		if err := rows.Scan(&c.ID, &c.NativeID, &c.Title, &c.ThreadKind, &personID); err != nil {
			return nil, err
		}
		if personID.Valid {
			c.ThreadPersonID = &personID.Int64
		}
		number, own := strings.CutPrefix(c.NativeID, PhoneHistoryNetwork+"/")
		key := strings.TrimPrefix(number, "+")
		if !own || !dialPadNumber(number) || seen[key] || !members.In(&c, profile) {
			continue
		}
		seen[key] = true
		out = append(out, DialNumber{Name: c.Title, Number: number})
	}
	return out, rows.Err()
}

// Dialable strings carry a digit and only the symbols that the telephone keypad can enter or
// remove as visual separators. In particular, call-log sentinel values are not numbers.
func dialPadNumber(number string) bool {
	number = strings.TrimSpace(number)
	if len(number) > 80 {
		return false
	}
	digit := false
	for i, ch := range number {
		switch {
		case ch >= '0' && ch <= '9':
			digit = true
		case ch == '+' && i == 0, strings.ContainsRune(" ()-.*#,;\u00a0\u202f", ch) && (ch != '-' || i > 0):
		default:
			return false
		}
	}
	return digit
}
