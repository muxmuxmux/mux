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
	People      int   `json:"people"`
	Messages    int   `json:"messages,omitempty"`
	Invitations int   `json:"invitations,omitempty"`
	At          int64 `json:"at"`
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
	return s.replaceFileImport(ctx, owner, entries, nil, nil)
}

func (s *Store) replaceFileImport(ctx context.Context, owner string, entries []DirectoryEntry,
	history map[string][]LinkedInArchiveEntry, matches map[string]int64) (FileImportStatus, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return FileImportStatus{}, err
	}
	defer tx.Rollback()

	id := FileImportAccountID(owner)
	if entries == nil && (owner == LinkedInExportNetwork+":device" || owner == FacebookExportNetwork+":device") {
		id = owner
	}
	var network string
	err = tx.QueryRowContext(ctx, `SELECT network FROM most_account WHERE id = ?`, owner).Scan(&network)
	if errors.Is(err, sql.ErrNoRows) {
		return FileImportStatus{}, errors.New("This account is no longer on this device")
	}
	if err != nil {
		return FileImportStatus{}, err
	}
	if history != nil && network != "linkedin" {
		return FileImportStatus{}, errors.New("Pick a LinkedIn account for this archive")
	}

	forget := entries == nil && history == nil
	status := FileImportStatus{}
	if !forget {
		var raw string
		err = tx.QueryRowContext(ctx, `SELECT value FROM most_source_state WHERE account_id = ? AND key = 'file_import'`, id).Scan(&raw)
		if err == nil {
			err = json.Unmarshal([]byte(raw), &status)
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return FileImportStatus{}, err
		}
	}
	if entries != nil || forget {
		var gen int64
		if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sync_gen), 0) + 1
			FROM most_identity_source WHERE account_id = ? AND origin = 'directory'`, id).Scan(&gen); err != nil {
			return FileImportStatus{}, err
		}
		if _, _, err = importIdentities(ctx, tx, id, OriginDirectory, gen, entries, true); err != nil {
			return FileImportStatus{}, err
		}
		if err = deleteFileImportRows(ctx, tx, id, gen); err != nil {
			return FileImportStatus{}, err
		}
		status.People = len(entries)
	}
	if forget {
		if _, err = tx.ExecContext(ctx, `DELETE FROM most_linkedin_archive WHERE account_id=?`, owner); err != nil {
			return FileImportStatus{}, err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM most_linkedin_archive_match WHERE account_id=?`, owner); err != nil {
			return FileImportStatus{}, err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM most_source_state WHERE account_id = ? AND key = 'file_import'`, id)
		if err == nil && id == owner {
			_, err = tx.ExecContext(ctx, `DELETE FROM most_account WHERE id = ?`, id)
		}
	} else {
		if err = replaceLinkedInHistory(ctx, tx, owner, history, matches); err != nil {
			return FileImportStatus{}, err
		}
		if m, ok := history[LinkedInArchiveMessage]; ok {
			status.Messages = len(m)
		}
		if i, ok := history[LinkedInArchiveInvitation]; ok {
			status.Invitations = len(i)
		}
		status.At = now()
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
	_, err := tx.ExecContext(ctx, `DELETE FROM most_identity WHERE (network IN (?, ?, ?) OR (network = 'linkedin' AND native_id LIKE 'owner/%')) AND id IN (
		SELECT identity_id FROM most_identity_source WHERE account_id = ? AND origin = 'directory' AND sync_gen < ?
	)`, LinkedInExportNetwork, FacebookExportNetwork, InstagramExportNetwork, id, before)
	return err
}
