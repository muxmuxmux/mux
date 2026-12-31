package store

import (
	"context"
	"database/sql"
	"errors"
)

const steamPersonMultiItem = `
	r.network = 'steam' AND pm.blast_id IS NOT NULL AND
	r.status IN ('sending', 'accepted') AND scope.profile_id = pm.profile_id AND it.id IS NOT NULL AND
	it.account_id = br.account_id AND it.conversation_id = r.conversation_id AND it.from_me = 1 AND
	it.relation_type = '' AND it.kind = 'message' AND it.summary = r.text AND
	instr(it.native_id, br.account_id || '/multi-pending/') = 1 AND
	EXISTS (SELECT 1 FROM most_blast_attempt a WHERE a.recipient_id = r.id AND a.item_native_id = r.item_native_id)`

// PendingSteamPersonMultiSend selects only a persisted source item on the platform's exact account.
func (s *Store) PendingSteamPersonMultiSend(ctx context.Context, account string) (*BroadcastRecipient, error) {
	lane, err := scanRecipient(s.queryer().QueryRowContext(ctx, `SELECT `+recipientCols+recipientFrom+`
		WHERE `+steamPersonMultiItem+` AND br.account_id = ? AND it.send_status = 'pending'
		ORDER BY r.blast_id, r.position LIMIT 1`, account))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return lane, err
}

// ClaimSteamPersonMultiSend lets the Android transport take the source item once. A claimed
// item is no longer eligible for dispatch, including after a crash or a lost request reply.
func (s *Store) ClaimSteamPersonMultiSend(ctx context.Context, lane *BroadcastRecipient) (bool, error) {
	if lane.PersonID == nil {
		return false, nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	reader := &Store{readTx: tx}
	allowed, err := reader.PersonMultiSendScope(ctx, *lane.PersonID, lane.ProfileID)
	if err != nil || !allowed[lane.ConversationID] {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE most_item SET send_status = 'retrying' WHERE native_id = ?
		AND send_status = 'pending' AND id IN (
			SELECT it.id `+recipientFrom+`
			JOIN most_conversation c ON c.id = r.conversation_id AND c.account_id = it.account_id
			JOIN most_account acct ON acct.id = c.account_id
			WHERE `+steamPersonMultiItem+` AND r.id = ? AND br.account_id = ?
			AND acct.network = 'steam' AND acct.state = 'CONNECTED'
			AND c.native_id = br.conversation_native_id AND c.kind = 'dm'
			AND c.thread_kind = 'person' AND c.thread_person_id = pm.person_id
			AND NOT EXISTS (SELECT 1 FROM most_request_chat req WHERE req.conversation_id = c.id)
			AND EXISTS (SELECT 1 FROM most_conversation_identity ci
				JOIN most_person_identity pi ON pi.identity_id = ci.identity_id AND pi.person_id = pm.person_id
				JOIN most_identity_source src ON src.identity_id = ci.identity_id AND src.account_id = c.account_id
				WHERE ci.conversation_id = c.id AND ci.identity_id = CAST(r.thread_key AS INTEGER)
				AND src.origin = 'directory' AND src.relation = 'friend'))`,
		lane.ItemNativeID, lane.ID, lane.FrozenAccountID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return false, err
	}
	return true, tx.Commit()
}

func (s *Store) CompleteSteamPersonMultiSend(ctx context.Context, account, attempt, receipt, status, note string, ts int64) (int64, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var recipient, localID, conversation int64
	err = tx.QueryRowContext(ctx, `SELECT r.id, it.id, it.conversation_id `+recipientFrom+`
		WHERE `+steamPersonMultiItem+` AND r.item_native_id = ? AND br.account_id = ?
		AND it.send_status = 'retrying'`, attempt, account).Scan(&recipient, &localID, &conversation)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if receipt == "" {
		if status != "failed" && status != "uncertain" {
			return 0, errors.New("invalid Steam attempt result")
		}
		if _, err = tx.ExecContext(ctx, `UPDATE most_item SET send_status = ?, send_error = ? WHERE id = ?`,
			status, note, localID); err != nil {
			return 0, err
		}
		return conversation, tx.Commit()
	}
	if status != "sent" || ts <= 0 {
		return 0, errors.New("invalid Steam acknowledgement")
	}

	// The provider's exact native ID can already exist if the live echo won the race.
	var existingID int64
	var sameSource bool
	err = tx.QueryRowContext(ctx, `SELECT id, account_id = ? AND conversation_id = ? AND from_me = 1
		AND kind = 'message' AND relation_type = '' FROM most_item WHERE native_id = ?`,
		account, conversation, receipt).Scan(&existingID, &sameSource)
	switch {
	case err == nil && sameSource:
		if _, err = tx.ExecContext(ctx, `UPDATE most_item SET send_status = 'sent', send_error = '' WHERE id = ?`, existingID); err != nil {
			return 0, err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM most_item WHERE id = ?`, localID); err != nil {
			return 0, err
		}
	case errors.Is(err, sql.ErrNoRows):
		if _, err = tx.ExecContext(ctx, `UPDATE most_item SET native_id = ?, ts = ?, send_status = 'sent', send_error = '' WHERE id = ?`,
			receipt, ts, localID); err != nil {
			return 0, err
		}
	case err == nil:
		return 0, errors.New("Steam acknowledgement belongs to another message")
	default:
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE most_blast_attempt SET item_native_id = ? WHERE recipient_id = ? AND item_native_id = ?`,
		receipt, recipient, attempt); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE most_blast_recipient SET item_native_id = ?,
		updated_ts = MAX(updated_ts + 1, ?) WHERE id = ?`, receipt, now(), recipient); err != nil {
		return 0, err
	}
	return conversation, tx.Commit()
}

// RecoverInterruptedSteamPersonMultiSends leaves unclaimed rows queued and holds attempts the
// platform might have sent. Steam does not confirm that replaying a client ID is safe.
func (s *Store) RecoverInterruptedSteamPersonMultiSends(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE most_item SET send_status = 'uncertain', send_error = ''
		WHERE send_status = 'retrying' AND id IN (
			SELECT it.id `+recipientFrom+` WHERE `+steamPersonMultiItem+`
		)`)
	return err
}
