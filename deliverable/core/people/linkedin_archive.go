package people

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"most/core/store"
)

// addLinkedInArchiveKeys adds only links proven for the account that imported the record.
func addLinkedInArchiveKeys(ctx context.Context, db *sql.DB, snap *snapshot) error {
	rows, err := db.QueryContext(ctx, `SELECT account_id, slug, identity_id FROM most_linkedin_archive_match`)
	if err != nil {
		return err
	}
	matches := map[[2]string]int64{}
	for rows.Next() {
		var owner, slug string
		var id int64
		if err = rows.Scan(&owner, &slug, &id); err != nil {
			rows.Close()
			return err
		}
		matches[[2]string{store.FileImportAccountID(owner), slug}] = id
	}
	err = rows.Err()
	rows.Close()
	if err != nil || len(matches) == 0 {
		return err
	}
	rows, err = db.QueryContext(ctx, `
		SELECT i.id,s.account_id,COALESCE(json_extract(i.extra,'$.export_url'),'')
		FROM most_identity i JOIN most_identity_source s ON s.identity_id=i.id
		WHERE i.network='linkedin' AND i.native_id LIKE 'owner/%' AND s.origin='directory'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var source, rawURL string
		if err = rows.Scan(&id, &source, &rawURL); err != nil {
			return err
		}
		slug := store.LinkedInProfileSlug(rawURL)
		peer, ok := matches[[2]string{source, slug}]
		peerIndex, hasPeer := snap.byID[peer]
		i, hasEntry := snap.byID[id]
		if slug == "" || !ok || !hasPeer || !hasEntry {
			continue
		}
		key := "linkedin-archive:" + strconv.FormatInt(peer, 10)
		snap.idents[i].Keys = append(snap.idents[i].Keys, key)
		snap.idents[peerIndex].Keys = append(snap.idents[peerIndex].Keys, key)
	}
	return rows.Err()
}

// LinkedIn account-scoped archive rows now belong to LinkedIn. Old merge operations still
// identify the same rows by their original refs.
func normalizeArchiveRef(ref Ref) Ref {
	if ref.Network == store.LinkedInExportNetwork && strings.HasPrefix(ref.NativeID, "owner/") {
		ref.Network = "linkedin"
	}
	return ref
}
