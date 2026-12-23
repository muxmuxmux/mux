package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

type matterNotificationReceipt struct {
	ID       int64 `json:"id"`
	Revision int64 `json:"revision"`
	RunID    int64 `json:"run_id"`
	At       int64 `json:"at"`
}

// ClaimMatterNotification records the local attempt before handing it to the OS.
// Content, provider references and authority credentials never enter the receipt.
func (s *Store) ClaimMatterNotification(ctx context.Context, profile string, id, revision, incomingRunID int64, now time.Time,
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
		if incomingRunID == 0 {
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
			if entry.RunID == incomingRunID || entry.ID == id && entry.Revision == revision {
				return nil
			}
			recent = append(recent, entry)
		}
		receipt, err := json.Marshal(append(recent, matterNotificationReceipt{id, revision, incomingRunID, now.UnixMilli()}))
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
