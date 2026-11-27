package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

const (
	LinkedInExportNetwork  = "linkedinexport"
	FacebookExportNetwork  = "fbexport"
	InstagramExportNetwork = "igexport"
)

func FileImportAccountID(owner string) string { return "file-import/" + owner }

// FileImportStatus describes the last complete import owned by one account.
type FileImportStatus struct {
	People int   `json:"people"`
	At     int64 `json:"at"`
}

func (s *Store) FileImportStatus(ctx context.Context, id string) (FileImportStatus, error) {
	var status FileImportStatus
	var raw string
	err := s.DB.QueryRowContext(ctx, `SELECT value FROM most_source_state WHERE account_id = ? AND key = 'file_import'`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return status, nil
	}
	if err != nil {
		return status, err
	}
	err = json.Unmarshal([]byte(raw), &status)
	return status, err
}

// ReplaceFileImport swaps one owner's complete file import in a single transaction. File import
// identities belong to that owner alone, so the export can replace their names, keys and extras.
func (s *Store) ReplaceFileImport(ctx context.Context, owner string, entries []DirectoryEntry) (FileImportStatus, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return FileImportStatus{}, err
	}
	defer tx.Rollback()

	id := FileImportAccountID(owner)
	if entries == nil && (owner == LinkedInExportNetwork+":device" || owner == FacebookExportNetwork+":device") {
		id = owner
	}
	var found bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM most_account WHERE id = ?)`, owner).Scan(&found)
	if err != nil {
		return FileImportStatus{}, err
	}
	if !found {
		return FileImportStatus{}, errors.New("This account is no longer on this device")
	}

	var gen int64
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sync_gen), 0) + 1
		FROM most_identity_source WHERE account_id = ? AND origin = 'directory'`, id).Scan(&gen)
	if err != nil {
		return FileImportStatus{}, err
	}
	if _, _, err = importIdentities(ctx, tx, id, OriginDirectory, gen, entries, true); err != nil {
		return FileImportStatus{}, err
	}
	if err = deleteFileImportRows(ctx, tx, id, gen); err != nil {
		return FileImportStatus{}, err
	}
	status := FileImportStatus{}
	if entries == nil {
		_, err = tx.ExecContext(ctx, `DELETE FROM most_source_state WHERE account_id = ? AND key = 'file_import'`, id)
		if err == nil && id == owner {
			_, err = tx.ExecContext(ctx, `DELETE FROM most_account WHERE id = ?`, id)
		}
	} else {
		status = FileImportStatus{People: len(entries), At: now()}
		raw, _ := json.Marshal(status)
		_, err = tx.ExecContext(ctx, `INSERT INTO most_source_state (account_id, key, value) VALUES (?, 'file_import', ?)
			ON CONFLICT (account_id, key) DO UPDATE SET value = excluded.value`, id, string(raw))
	}
	if err != nil {
		return FileImportStatus{}, err
	}
	if err = tx.Commit(); err != nil {
		return FileImportStatus{}, err
	}
	s.identityChanged(0)
	return status, nil
}

// deleteFileImportRows removes only identities created by that file import, leaving live directory
// identities alone. File import identities never take part in conversations.
func deleteFileImportRows(ctx context.Context, tx *sql.Tx, id string, before int64) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM most_identity WHERE network IN (?, ?, ?) AND id IN (
		SELECT identity_id FROM most_identity_source WHERE account_id = ? AND origin = 'directory' AND sync_gen < ?
	)`, LinkedInExportNetwork, FacebookExportNetwork, InstagramExportNetwork, id, before)
	return err
}
