package store

import (
	"context"
	"strings"
)

const (
	googleDocsComments = "comments-noreply@docs.google.com"
	googleDriveShares  = "drive-shares-dm-noreply@google.com"
)

// IsGoogleDocsNotificationAddress recognizes mail service routes shared by Docs authors.
// The display name is supplied separately and does not establish a person's address.
func IsGoogleDocsNotificationAddress(address string) bool {
	address = strings.ToLower(strings.TrimSpace(address))
	if address == googleDocsComments || address == googleDriveShares {
		return true
	}
	local, domain, ok := strings.Cut(address, "@")
	return ok && domain == "docs.google.com" && strings.HasPrefix(local, "d+") && len(local) > 2
}

// RepairGoogleDocsNotificationPeople removes generated mail identities for exact service routes.
// The remaining contact decisions, items, and raw mail stay in their original stores. Foreign keys
// clear projected sender and participant links, and startup grouping reclassifies their threads.
func (s *Store) RepairGoogleDocsNotificationPeople(ctx context.Context) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT i.id,i.native_id FROM most_identity i
		WHERE i.mxid IS NULL AND i.network IN ('email','gmail','outlook','imap','pop3')
		AND (i.native_id IN (?,?) OR i.native_id LIKE 'd+%@docs.google.com')
		AND NOT EXISTS (SELECT 1 FROM most_account a WHERE a.network=i.network AND a.login_id=i.native_id)`,
		googleDocsComments, googleDriveShares)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		var address string
		if err := rows.Scan(&id, &address); err != nil {
			rows.Close()
			return err
		}
		if IsGoogleDocsNotificationAddress(address) {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `DELETE FROM most_identity WHERE id=?`, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
