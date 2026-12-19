package portablebackup

import (
	"context"
	"database/sql"

	"most/core/store"
)

func scanArchiveContactDecision(row *sql.Rows, value *store.ArchiveContactDecision) error {
	if err := row.Scan(&value.ID, &value.TS, &value.Kind, &value.Args); err != nil {
		return err
	}
	if !value.Valid() {
		return errInvalid
	}
	return nil
}

func validateArchiveContactDecisions(ctx context.Context, db *sql.DB, version int) error {
	const selectRows = "SELECT op_id,timestamp,kind,args FROM "
	const all = selectRows + "contact_decisions UNION ALL " + selectRows + "carried_contact_decisions"
	for decision, err := range archiveRows(ctx, db, all, scanArchiveContactDecision) {
		if err != nil {
			return err
		}
		if version < 7 && decision.Kind == "dismiss" {
			return errInvalid
		}
	}
	return nil
}

func setArchiveContactDecisions(ctx context.Context, db *sql.DB, prefix string, preview *CurrentArchivePreview, archive *store.CurrentArchiveImport) error {
	var count int64
	if err := db.QueryRowContext(ctx, prependArchiveScope(prefix, "SELECT count(*) FROM contact_decisions")).Scan(&count); err != nil {
		return err
	}
	preview.ContactDecisions += count
	if count > 0 {
		archive.ContactDecisions = archiveRows(ctx, db,
			prependArchiveScope(prefix, "SELECT op_id,timestamp,kind,args FROM contact_decisions ORDER BY timestamp,op_id"),
			scanArchiveContactDecision)
	}
	return nil
}

// A new library has no prior profile map. Retain decisions from relayed
// sources and direct dismissals as imported Global reviews.
func materializeArchivedReviews(ctx context.Context, db *sql.DB, original manifest) error {
	if original.Schema < 6 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id, origin := unifiedArchiveID(original), original.Unified.OriginID()
	if _, err = tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO most_current_archive(id,profile_id,imported_ts)
		SELECT archive_id,?,0 FROM recovery.carried_contact_decisions
		UNION SELECT ?,?,0 WHERE EXISTS(SELECT 1 FROM recovery.contact_decisions WHERE kind='dismiss')
	`, store.GlobalProfile, id, store.GlobalProfile); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO most_archive_contact_decision(archive_id,op_id,ts,kind,args)
		SELECT archive_id,op_id,timestamp,kind,args FROM recovery.carried_contact_decisions
		UNION ALL SELECT ?,op_id,timestamp,kind,args FROM recovery.contact_decisions WHERE kind='dismiss'
	`, id); err != nil {
		return err
	}
	if origin != "" {
		if _, err = tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO most_archive_origin(archive_id,origin)
			SELECT id,? FROM most_current_archive WHERE id=?
		`, origin, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
