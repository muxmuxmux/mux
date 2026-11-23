// Package people groups identities into persons (see people.md).
//
// This first build implements only the exact-key auto-merge: an identity joins the person of any
// other identity that shares a normalized phone or email key; otherwise it gets a person of its own.
// Suggestions, contacts-based grouping and the manual merge/split log are not implemented yet.
package people

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode"

	"most/core/store"
)

// Resolve returns the person of an identity, creating or auto-merging it as needed.
func Resolve(ctx context.Context, s *store.Store, identityID int64) (int64, error) {
	var personID int64
	err := s.DB.QueryRowContext(ctx, `SELECT person_id FROM most_person_identity WHERE identity_id = ? LIMIT 1`, identityID).Scan(&personID)
	if err == nil {
		return personID, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	err = s.DB.QueryRowContext(ctx, `
		SELECT pi.person_id FROM most_identity_key k
		JOIN most_identity_key other ON other.type = k.type AND other.value = k.value AND other.identity_id <> k.identity_id
		JOIN most_person_identity pi ON pi.identity_id = other.identity_id
		WHERE k.identity_id = ? LIMIT 1`, identityID).Scan(&personID)
	source := "auto"
	if errors.Is(err, sql.ErrNoRows) {
		ident, err := s.GetIdentity(ctx, identityID)
		if err != nil || ident == nil {
			return 0, err
		}
		res, err := s.DB.ExecContext(ctx, `INSERT INTO most_person (display_name, avatar) VALUES (?, ?)`, ident.DisplayName, ident.Avatar)
		if err != nil {
			return 0, err
		}
		personID, _ = res.LastInsertId()
	} else if err != nil {
		return 0, err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, personID, identityID, source)
	return personID, err
}

// RefreshName gives a person the identity's name when the person has none yet.
func RefreshName(ctx context.Context, s *store.Store, identityID int64, name string) error {
	if name == "" {
		return nil
	}
	_, err := s.DB.ExecContext(ctx, `
		UPDATE most_person SET display_name = ?
		WHERE display_name = '' AND id IN (SELECT person_id FROM most_person_identity WHERE identity_id = ?)`, name, identityID)
	return err
}

// NormalizePhone returns an E.164 number for inputs that already carry a country code, or "".
func NormalizePhone(raw string) string {
	raw = strings.TrimSpace(raw)
	hasPlus := strings.HasPrefix(raw, "+")
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	digits := b.String()
	if len(digits) < 7 || len(digits) > 15 {
		return ""
	}
	if !hasPlus && strings.HasPrefix(digits, "00") {
		digits = digits[2:]
	}
	return "+" + digits
}

// NormalizeEmail lowercases an address. Gmail dot/+tag folding happens at match time, not here.
func NormalizeEmail(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if !strings.Contains(raw, "@") {
		return ""
	}
	return raw
}
