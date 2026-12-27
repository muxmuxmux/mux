package store

import (
	"context"
	"database/sql"
	"errors"
)

const localLogoutStateError = "LOCAL_LOGOUT"
const instagramLogoutIdentityKey = "instagram.logout_identity"

func (a *Account) LoggedOutLocally() bool {
	return a.State == "LOGGED_OUT" && a.StateError == localLogoutStateError
}

// LogOutInstagram clears the connector's reusable credentials but retains its exact login,
// bridge portal mappings, and all application history.
func (s *Store) LogOutInstagram(ctx context.Context, accountID, loginID, identity string, metadata []byte) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE most_account
		SET state = 'LOGGED_OUT', state_error = ?, state_message = '', updated_ts = ?
		WHERE id = ? AND kind = 'chat' AND network = 'instagram' AND bridge_id = 'instagram' AND login_id = ?`,
		localLogoutStateError, now(), accountID, loginID)
	if err != nil {
		return err
	}
	if count, err := res.RowsAffected(); err != nil || count != 1 {
		return errors.Join(err, errors.New("the Instagram account is no longer available"))
	}
	res, err = tx.ExecContext(ctx, `UPDATE user_login SET metadata = ? WHERE bridge_id = 'instagram' AND id = ?`, string(metadata), loginID)
	if err != nil {
		return err
	}
	if count, err := res.RowsAffected(); err != nil || count != 1 {
		return errors.Join(err, errors.New("the Instagram sign-in is no longer available"))
	}
	if err := forgetInstagramConnection(ctx, tx, loginID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO most_source_state (account_id, key, value) VALUES (?, ?, ?)
		ON CONFLICT (account_id, key) DO UPDATE SET value = excluded.value`,
		accountID, instagramLogoutIdentityKey, identity); err != nil {
		return err
	}
	return tx.Commit()
}

// InstagramLogoutIdentity is the authenticated provider ID captured before local logout.
func (s *Store) InstagramLogoutIdentity(ctx context.Context, accountID string) (string, error) {
	return s.SourceState(ctx, accountID, instagramLogoutIdentityKey)
}

func forgetInstagramConnection(ctx context.Context, tx *sql.Tx, loginID string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM meta_reconnection_state WHERE bridge_id = 'instagram' AND login_id = ?`, loginID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM meta_instagram_seq_id WHERE bridge_id = 'instagram' AND login_id = ?`, loginID)
	return err
}

// ScrubLoggedOutInstagram runs after the bridge's tables are ready and before it loads logins.
// A connector write interrupted during logout must not reintroduce credentials on restart.
func (s *Store) ScrubLoggedOutInstagram(ctx context.Context) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	const loggedOut = `SELECT login_id FROM most_account
		WHERE kind = 'chat' AND network = 'instagram' AND bridge_id = 'instagram' AND state_error = ?`
	if _, err = tx.ExecContext(ctx, `UPDATE user_login SET metadata = json_remove(metadata,
		'$.cookies', '$.wa_device_id', '$.push_keys', '$.login_ua', '$.native_session',
		'$.native_push_keys', '$.instagram_native_session', '$.history_device')
		WHERE bridge_id = 'instagram' AND id IN (`+loggedOut+`)`, localLogoutStateError); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM meta_reconnection_state WHERE bridge_id = 'instagram' AND login_id IN (`+loggedOut+`)`, localLogoutStateError); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM meta_instagram_seq_id WHERE bridge_id = 'instagram' AND login_id IN (`+loggedOut+`)`, localLogoutStateError); err != nil {
		return err
	}
	return tx.Commit()
}

// RestoreInstagramLogin runs after an explicit successful provider sign-in to the same login.
func (s *Store) RestoreInstagramLogin(ctx context.Context, id, loginID, identity, state string) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE most_account
		SET state = ?, state_error = '', state_message = '', updated_ts = ?
		WHERE id = ? AND kind = 'chat' AND network = 'instagram' AND bridge_id = 'instagram' AND login_id = ? AND state_error = ?
		AND EXISTS (SELECT 1 FROM most_source_state WHERE account_id = ? AND key = ? AND value = ?)`,
		state, now(), id, loginID, localLogoutStateError, id, instagramLogoutIdentityKey, identity)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM most_source_state WHERE account_id = ? AND key = ?`, id, instagramLogoutIdentityKey); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
