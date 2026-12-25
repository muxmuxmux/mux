package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

type MatterNotificationOrigin struct {
	RunID         int64
	SourceVersion string
}

type matterNotificationReceipt struct {
	ID            int64  `json:"id"`
	Revision      int64  `json:"revision"`
	RunID         int64  `json:"run_id"`
	At            int64  `json:"at"`
	SourceVersion string `json:"source_version,omitempty"`
}

// ClaimMatterNotification records the local attempt before handing it to the OS.
// The source version is an opaque fingerprint. The receipt retains no content,
// provider references or authority credentials.
func (s *Store) ClaimMatterNotification(ctx context.Context, profile string, id, revision int64, origin MatterNotificationOrigin, now time.Time,
	validate func(*Store, InboxFollowup) error) (bool, error) {
	const scope, key = "muxai.local", "matter_notification_receipts"
	var claimed bool
	err := s.withActiveMatterProfile(ctx, profile, func(reader *Store, tx *sql.Tx) error {
		matter, err := reader.InboxFollowup(ctx, profile, id)
		if err != nil {
			return err
		}
		if matter.Revision != revision || matter.ClosedTS != 0 {
			return ErrInboxFollowupRevision
		}
		if err := validate(reader, matter); err != nil {
			return err
		}
		if origin.RunID == 0 {
			// The interactive broker consumes each exact approval once.
			claimed = true
			return nil
		}
		prefs, err := reader.Prefs(ctx, scope)
		if err != nil {
			return err
		}
		var entries []matterNotificationReceipt
		if value := prefs[key]; value != "" {
			if err := json.Unmarshal([]byte(value), &entries); err != nil {
				return err
			}
		}
		recent := entries[:0]
		for _, entry := range entries {
			if entry.At <= now.Add(-24*time.Hour).UnixMilli() {
				continue
			}
			sameSource := origin.SourceVersion != "" && entry.SourceVersion == origin.SourceVersion
			if entry.RunID == origin.RunID || entry.ID == id && (entry.Revision == revision || sameSource) {
				return nil
			}
			recent = append(recent, entry)
		}
		receipt, err := json.Marshal(append(recent, matterNotificationReceipt{
			ID: id, Revision: revision, RunID: origin.RunID, At: now.UnixMilli(), SourceVersion: origin.SourceVersion,
		}))
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO most_pref(scope,key,value,updated_ts) VALUES (?,?,?,?)
ON CONFLICT(scope,key) DO UPDATE SET value=excluded.value,updated_ts=excluded.updated_ts`,
			scope, key, string(receipt), now.UnixMilli()); err != nil {
			return err
		}
		claimed = true
		return nil
	})
	return claimed && err == nil, err
}
