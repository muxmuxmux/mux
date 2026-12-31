package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

const facebookProfileKey = "file_import/facebook_owner_profile"

type FacebookBirthday struct {
	Year  int `json:"year,omitempty"`
	Month int `json:"month"`
	Day   int `json:"day"`
}

// FacebookArchiveProfile is an account-scoped, device-local archive record.
// It never participates in identity matching or connector profile resolution.
type FacebookArchiveProfile struct {
	Source                string            `json:"source"`
	Verification          string            `json:"verification"`
	ProfileURI            string            `json:"profile_uri"`
	Name                  string            `json:"name,omitempty"`
	Email                 string            `json:"email,omitempty"`
	Birthday              *FacebookBirthday `json:"birthday,omitempty"`
	Gender                string            `json:"gender,omitempty"`
	PreviousNames         []string          `json:"previous_names,omitempty"`
	RegistrationTimestamp int64             `json:"registration_timestamp,omitempty"`
}

type facebookProfileSnapshot struct {
	Profile FacebookArchiveProfile `json:"profile"`
	LoginID string                 `json:"login_id"`
}

var ErrFacebookProfileOwner = errors.New("The Facebook archive profile does not match the selected account")

func (s *Store) FacebookArchiveProfile(ctx context.Context, owner string) (*FacebookArchiveProfile, error) {
	var raw string
	err := s.queryer().QueryRowContext(ctx, `SELECT st.value FROM most_source_state st
 JOIN most_account a ON st.account_id='file-import/' || a.id
 WHERE a.id=? AND a.network='messenger' AND a.login_id<>''
 AND st.key=? AND json_extract(st.value,'$.login_id')=a.login_id`, owner, facebookProfileKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var row facebookProfileSnapshot
	if err = json.Unmarshal([]byte(raw), &row); err != nil {
		return nil, err
	}
	return &row.Profile, nil
}

func saveFacebookArchiveProfile(ctx context.Context, tx *sql.Tx, owner, loginID string, profile FacebookArchiveProfile) error {
	if profile.Source != "facebook_archive" || profile.ProfileURI == "" ||
		(profile.Verification != "linked_account" && profile.Verification != "archive_only") {
		return errors.New("Invalid Facebook archive profile")
	}

	var current string
	err := tx.QueryRowContext(ctx, `SELECT login_id FROM most_account WHERE id=? AND network='messenger'`, owner).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (current == "" || current != loginID) {
		return ErrFacebookProfileOwner
	}
	if err != nil {
		return err
	}
	raw, err := json.Marshal(facebookProfileSnapshot{profile, loginID})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO most_source_state(account_id,key,value) VALUES(?,?,?)
 ON CONFLICT(account_id,key) DO UPDATE SET value=excluded.value WHERE value<>excluded.value`,
		FileImportAccountID(owner), facebookProfileKey, string(raw))
	return err
}

// ApplyFacebookArchiveProfile imports only the explicitly reviewed owner's
// profile when this section is alone; a mixed file commits in one transaction.
func (s *Store) ApplyFacebookArchiveProfile(ctx context.Context, owner, loginID string, profile FacebookArchiveProfile, entries []DirectoryEntry, incremental bool) (FileImportStatus, error) {
	snapshot := &facebookProfileSnapshot{profile, loginID}
	if entries != nil {
		status, _, err := s.applyFileImport(ctx, owner, entries, nil, nil, nil, nil, incremental, snapshot)
		return status, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return FileImportStatus{}, err
	}
	defer tx.Rollback()
	if err = saveFacebookArchiveProfile(ctx, tx, owner, loginID, profile); err != nil {
		return FileImportStatus{}, err
	}
	status, err := loadFileImportStatus(ctx, tx, FileImportAccountID(owner))
	if err != nil {
		return status, err
	}
	return status, tx.Commit()
}
