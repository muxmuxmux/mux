package portablebackup

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"

	"most/core/store"
)

const archiveContactPinProjection = `
	WITH local AS (
		SELECT i.network,p.thread_key,p.pinned,p.position,
			max(p.updated_ts,coalesce((SELECT min(max(old.updated_ts)+1,253402300799999)
				FROM live.most_archive_contact_pin old WHERE old.thread_key=p.thread_key),0)) AS updated_ts,l.person_id
		FROM live.most_pin p JOIN live.most_identity i ON p.thread_key='person:'||i.network||'/'||i.native_id
		LEFT JOIN live.most_person_identity l ON l.identity_id=i.id
		WHERE i.network<>'mux_archive'
	), alias_choices AS (
		SELECT i.network,p.thread_key,local.pinned,local.position,
			max(local.updated_ts,min(p.updated_ts+1,253402300799999)) AS updated_ts,
			row_number() OVER (PARTITION BY p.thread_key ORDER BY local.pinned DESC,local.position,local.thread_key,p.updated_ts DESC) AS rank
		FROM live.most_archive_contact_pin p
		JOIN live.most_identity i ON p.thread_key='person:'||i.network||'/'||i.native_id
		JOIN live.most_person_identity l ON l.identity_id=i.id
		JOIN local ON local.person_id=l.person_id
		WHERE instr('` + store.PortableContactNetworks + `',','||i.network||',')>0
			AND NOT EXISTS(SELECT 1 FROM local same WHERE same.thread_key=p.thread_key)
	), scoped_choices AS (
		SELECT substr(c.thread_key,8,instr(substr(c.thread_key,8),'/')-1) AS network,c.thread_key,
			min(c.pinned) AS pinned,min(c.position) AS position,
			max(max(c.updated_ts),coalesce((SELECT min(max(old.updated_ts)+1,253402300799999)
				FROM live.most_archive_contact_pin old WHERE old.thread_key=c.thread_key),0)) AS updated_ts
		FROM live.most_archive_contact_pin_choice c
		WHERE c.archive_scope='' AND NOT EXISTS (SELECT 1 FROM local p WHERE p.thread_key=c.thread_key)
			AND NOT EXISTS (SELECT 1 FROM alias_choices p WHERE p.thread_key=c.thread_key)
		GROUP BY c.thread_key HAVING min(c.pinned)=max(c.pinned) AND min(c.position)=max(c.position)
	)
	SELECT network,thread_key,pinned,position,updated_ts FROM local
	UNION ALL SELECT network,thread_key,pinned,position,updated_ts FROM alias_choices WHERE rank=1
	UNION ALL SELECT network,thread_key,pinned,position,updated_ts FROM scoped_choices`

const validPinRows = ` WHERE thread_key GLOB 'person:*/*' AND length(thread_key) BETWEEN 10 AND 4168
	AND instr(substr(thread_key,8),'/') BETWEEN 2 AND 65
	AND length(CAST(substr(thread_key,8+instr(substr(thread_key,8),'/')) AS BLOB)) BETWEEN 1 AND 4096
	AND thread_key NOT GLOB 'person:mux_archive/*'
	AND pinned IN (0,1) AND position BETWEEN 0 AND 2147483647
	AND updated_ts BETWEEN 0 AND 253402300799999`

func validateArchiveContactPins(ctx context.Context, db *sql.DB) error {
	for _, table := range []string{"contact_pins", "carried_contact_pins"} {
		var invalid bool
		query := "SELECT EXISTS(SELECT 1 FROM (SELECT network,thread_key,pinned,position,updated_ts FROM " + table +
			" EXCEPT SELECT network,thread_key,pinned,position,updated_ts FROM " + table + validPinRows +
			" AND thread_key LIKE 'person:'||network||'/%'))"
		if err := db.QueryRowContext(ctx, query).Scan(&invalid); err != nil {
			return err
		}
		if invalid {
			return errInvalid
		}
	}
	return nil
}

func setArchiveContactPins(ctx context.Context, db *sql.DB, prefix, table string, preview *CurrentArchivePreview, archive *store.CurrentArchiveImport) error {
	var count int64
	query := prependArchiveScope(prefix, "SELECT count(*) FROM "+table+validPinRows)
	if err := db.QueryRowContext(ctx, query).Scan(&count); err != nil {
		return err
	}
	preview.ContactPins += count
	if count > 0 {
		previous := archive.ContactPins
		current := archiveRows(ctx, db, prependArchiveScope(prefix,
			"SELECT thread_key,pinned,position,updated_ts FROM "+table+validPinRows+" ORDER BY position,thread_key"),
			func(row *sql.Rows, p *store.Pin) error {
				if err := row.Scan(&p.Key, &p.Pinned, &p.Position, &p.UpdatedTS); err != nil {
					return err
				}
				if !store.ValidArchivePersonPin(*p) {
					return errInvalid
				}
				return nil
			})
		archive.ContactPins = func(yield func(store.Pin, error) bool) {
			if previous != nil {
				for p, err := range previous {
					if !yield(p, err) || err != nil {
						return
					}
				}
			}
			current(yield)
		}
	}
	return nil
}

func materializeArchivedPins(ctx context.Context, db *sql.DB, recovery string, original manifest) error {
	if original.Schema < 8 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id := unifiedArchiveID(original)
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO most_current_archive(id,profile_id,imported_ts)
		SELECT archive_id,?,0 FROM recovery.carried_contact_pins`+validPinRows+
		` UNION SELECT ?,?,0 WHERE EXISTS(SELECT 1 FROM recovery.contact_pins`+validPinRows+`)`,
		store.GlobalProfile, id, store.GlobalProfile); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO most_archive_contact_pin
		SELECT archive_id,thread_key,pinned,position,updated_ts FROM recovery.carried_contact_pins`+validPinRows+
		` UNION ALL SELECT ?,thread_key,pinned,position,updated_ts FROM recovery.contact_pins`+validPinRows, id); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}

	// Fresh setup materializes the live projection as a whole. For relayed
	// history, restore only the carried contacts needed by the chosen pins.
	projected, err := openUnified(filepath.Join(recovery, unifiedDB), true)
	if err != nil {
		return err
	}
	defer projected.Close()
	var count int
	if err = projected.QueryRowContext(ctx, "SELECT count(*) FROM carried_contact_pins WHERE pinned=1").Scan(&count); err != nil || count == 0 {
		return err
	}
	preview := CurrentArchivePreview{Unsupported: map[string]int64{}}
	carried, err := currentCarriedArchives(ctx, projected, store.CurrentArchiveImport{ID: id},
		*original.Unified, UnifiedSelection{Categories: []string{"contacts"}}, &preview)
	if err != nil {
		return err
	}
	for _, archive := range carried {
		if archive.ContactPins == nil || archive.Contacts == nil {
			continue
		}
		anchors := map[string]bool{}
		for pin, err := range archive.ContactPins {
			if err != nil {
				return err
			}
			if pin.Pinned {
				anchors[pin.Key] = true
			}
		}
		if len(anchors) == 0 {
			continue
		}
		contacts := archive.Contacts
		input := store.CurrentArchiveImport{ID: archive.ID, Transfer: true}
		input.Contacts = func(yield func(store.CurrentArchiveContact, error) bool) {
			for contact, err := range contacts {
				if err != nil {
					yield(contact, err)
					return
				}
				if slices.ContainsFunc(contact.Identities, func(i store.CurrentArchiveIdentity) bool {
					return anchors[store.PersonPinKey(i.Network, i.NativeID)]
				}) && !yield(contact, nil) {
					return
				}
			}
		}
		if _, err = store.New(db).ApplyCurrentArchive(ctx, store.GlobalProfile, input); err != nil {
			return err
		}
	}
	return nil
}
