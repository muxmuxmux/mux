package store

import (
	"context"
	"database/sql"
	"errors"
)

// Message blasts (outbound.md "Message blasts"): one row per blast and one per recipient, in review
// order. The queue lives in most_blast_recipient so it survives restarts.

// BlastRecipient is one recipient of a blast.
type BlastRecipient struct {
	ID             int64  `json:"id"`
	BlastID        int64  `json:"blast_id"`
	Position       int    `json:"position"`
	ThreadKey      string `json:"-"`
	PersonID       *int64 `json:"person_id,omitempty"`
	ConversationID int64  `json:"conversation_id"`
	Network        string `json:"network"`
	Name           string `json:"name"`
	Text           string `json:"text"`
	Status         string `json:"status"`
	Error          string `json:"error,omitempty"`
	ItemNativeID   string `json:"item_native_id,omitempty"`
	Attempts       int    `json:"attempts"`
	SentTS         int64  `json:"sent_ts,omitempty"`
	// ItemStatus is the sent item's own status as the network reported it (sent, failed, …).
	ItemStatus string `json:"item_status,omitempty"`
	ItemError  string `json:"item_error,omitempty"`
}

// Failed reports whether the recipient's send failed, either at the send or later on the network.
func (r *BlastRecipient) Failed() bool {
	return r.Status == "failed" || (r.Status == "sent" && r.ItemStatus == "failed")
}

// Blast is one blast with its recipients' counts.
type Blast struct {
	ID           int64             `json:"id"`
	BodyTemplate string            `json:"body_template"`
	CreatedTS    int64             `json:"created_ts"`
	Status       string            `json:"status"`
	Total        int               `json:"total"`
	Queued       int               `json:"queued"`
	Sent         int               `json:"sent"`
	Failed       int               `json:"failed"`
	Cancelled    int               `json:"cancelled"`
	Recipients   []*BlastRecipient `json:"recipients,omitempty"`
}

// CreateBlast stores a confirmed blast with every recipient queued.
func (s *Store) CreateBlast(ctx context.Context, body string, recipients []*BlastRecipient) (int64, error) {
	if len(recipients) == 0 {
		return 0, errors.New("a blast needs at least one recipient")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	ts := now()
	res, err := tx.ExecContext(ctx, `INSERT INTO most_blast (body_template, created_ts, confirmed_ts, status) VALUES (?, ?, ?, 'sending')`, body, ts, ts)
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	for i, r := range recipients {
		var person any
		if r.PersonID != nil {
			person = *r.PersonID
		}
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO most_blast_recipient (blast_id, position, thread_key, person_id, conversation_id, network, name, text, status, updated_ts)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'queued', ?)`,
			id, i, r.ThreadKey, person, r.ConversationID, r.Network, r.Name, r.Text, ts); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

const recipientCols = `r.id, r.blast_id, r.position, r.thread_key, r.person_id, r.conversation_id, r.network, r.name, r.text,
	r.status, r.error, r.item_native_id, r.attempts, COALESCE(r.sent_ts, 0), COALESCE(it.send_status, ''), COALESCE(it.send_error, '')`

const recipientFrom = ` FROM most_blast_recipient r LEFT JOIN most_item it ON r.item_native_id <> '' AND it.native_id = r.item_native_id `

func scanRecipient(row interface{ Scan(...any) error }) (*BlastRecipient, error) {
	var r BlastRecipient
	var person sql.NullInt64
	err := row.Scan(&r.ID, &r.BlastID, &r.Position, &r.ThreadKey, &person, &r.ConversationID, &r.Network, &r.Name, &r.Text,
		&r.Status, &r.Error, &r.ItemNativeID, &r.Attempts, &r.SentTS, &r.ItemStatus, &r.ItemError)
	if person.Valid {
		r.PersonID = &person.Int64
	}
	return &r, err
}

func (s *Store) queryRecipients(ctx context.Context, where string, args ...any) ([]*BlastRecipient, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+recipientCols+recipientFrom+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*BlastRecipient
	for rows.Next() {
		r, err := scanRecipient(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func countRecipients(b *Blast, rs []*BlastRecipient) {
	b.Total = len(rs)
	for _, r := range rs {
		switch {
		case r.Failed():
			b.Failed++
		case r.Status == "sent":
			b.Sent++
		case r.Status == "cancelled":
			b.Cancelled++
		default:
			b.Queued++
		}
	}
	if b.Queued == 0 {
		b.Status = "done"
	}
}

// GetBlast returns a blast with its recipients in review order, or nil.
func (s *Store) GetBlast(ctx context.Context, id int64) (*Blast, error) {
	var b Blast
	err := s.DB.QueryRowContext(ctx, `SELECT id, body_template, created_ts, status FROM most_blast WHERE id = ?`, id).
		Scan(&b.ID, &b.BodyTemplate, &b.CreatedTS, &b.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if b.Recipients, err = s.queryRecipients(ctx, `WHERE r.blast_id = ? ORDER BY r.position`, id); err != nil {
		return nil, err
	}
	countRecipients(&b, b.Recipients)
	return &b, nil
}

// ListBlasts returns every blast, newest first, with counts but without recipients.
func (s *Store) ListBlasts(ctx context.Context) ([]*Blast, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM most_blast ORDER BY created_ts DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	out := []*Blast{}
	for _, id := range ids {
		b, err := s.GetBlast(ctx, id)
		if err != nil {
			return nil, err
		}
		if b != nil {
			b.Recipients = nil
			out = append(out, b)
		}
	}
	return out, nil
}

// QueuedRecipients lists every queued recipient, oldest blast first, in review order.
func (s *Store) QueuedRecipients(ctx context.Context) ([]*BlastRecipient, error) {
	return s.queryRecipients(ctx, `WHERE r.status = 'queued' ORDER BY r.blast_id, r.position`)
}

// MarkRecipientSending records that a send is starting. It reports false when the recipient is no
// longer queued (stopped meanwhile), so it is not sent.
func (s *Store) MarkRecipientSending(ctx context.Context, id int64) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE most_blast_recipient SET status = 'sending', attempts = attempts + 1, error = '', updated_ts = ?
		WHERE id = ? AND status = 'queued'`, now(), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// FinishRecipient records a send's outcome: sent with its item, or failed with the error.
func (s *Store) FinishRecipient(ctx context.Context, id int64, itemNativeID string, sendErr error) error {
	ts := now()
	if sendErr != nil {
		_, err := s.DB.ExecContext(ctx, `UPDATE most_blast_recipient SET status = 'failed', error = ?, item_native_id = ?, updated_ts = ? WHERE id = ?`,
			sendErr.Error(), itemNativeID, ts, id)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE most_blast_recipient SET status = 'sent', error = '', item_native_id = ?, sent_ts = ?, updated_ts = ? WHERE id = ?`,
		itemNativeID, ts, ts, id)
	return err
}

// FailRecipient marks a queued recipient failed without sending (its chat is gone).
func (s *Store) FailRecipient(ctx context.Context, id int64, msg string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE most_blast_recipient SET status = 'failed', error = ?, updated_ts = ? WHERE id = ? AND status = 'queued'`, msg, now(), id)
	return err
}

// InterruptedSendError is the error of a send that was in progress when the core stopped.
const InterruptedSendError = "interrupted; check the chat before retrying"

// RecoverInterruptedSends marks sends left in progress by a stop as failed, never as queued, so a
// restart cannot send a duplicate (outbound.md).
func (s *Store) RecoverInterruptedSends(ctx context.Context) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE most_blast_recipient SET status = 'failed', error = ?, updated_ts = ? WHERE status = 'sending'`,
		InterruptedSendError, now())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// RetryFailed puts only the blast's failed recipients back in the queue.
func (s *Store) RetryFailed(ctx context.Context, blastID int64) (int, error) {
	rs, err := s.queryRecipients(ctx, `WHERE r.blast_id = ?`, blastID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range rs {
		if !r.Failed() {
			continue
		}
		if _, err = s.DB.ExecContext(ctx, `UPDATE most_blast_recipient SET status = 'queued', error = '', item_native_id = '', sent_ts = NULL, updated_ts = ? WHERE id = ?`,
			now(), r.ID); err != nil {
			return n, err
		}
		n++
	}
	if n > 0 {
		_, err = s.DB.ExecContext(ctx, `UPDATE most_blast SET status = 'sending' WHERE id = ?`, blastID)
	}
	return n, err
}

// StopBlast cancels every recipient still queued.
func (s *Store) StopBlast(ctx context.Context, blastID int64) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE most_blast_recipient SET status = 'cancelled', updated_ts = ? WHERE blast_id = ? AND status = 'queued'`, now(), blastID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// BlastSendsSince counts blast sends on a network since ts, for the hourly cap.
func (s *Store) BlastSendsSince(ctx context.Context, network string, ts int64) (int, int64, error) {
	var n int
	var oldest sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*), MIN(sent_ts) FROM most_blast_recipient WHERE network = ? AND sent_ts >= ?`, network, ts).Scan(&n, &oldest)
	return n, oldest.Int64, err
}

// LastBlastSend returns the time of the latest blast send on a network, or 0.
func (s *Store) LastBlastSend(ctx context.Context, network string) (int64, error) {
	var ts sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT MAX(sent_ts) FROM most_blast_recipient WHERE network = ?`, network).Scan(&ts)
	return ts.Int64, err
}

// MessageCount counts a conversation's messages (not edits or reactions), for the rule that a blast
// only goes to conversations that already hold a message.
func (s *Store) MessageCount(ctx context.Context, convID int64) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT 1 FROM most_item WHERE conversation_id = ? AND relation_type = '' LIMIT 1)`, convID).Scan(&n)
	return n, err
}
