package store

import "context"

// ManagedCutoverQueue reads the Store version and durable unsettled sends in one read snapshot.
// Keep the predicate in sync with MuxReleaseState.UNSETTLED_SENDS, the developer-only probe.
func (s *Store) ManagedCutoverQueue(ctx context.Context) (version, unsettled int, err error) {
	err = s.queryer().QueryRowContext(ctx, `SELECT (SELECT version FROM most_version), (`+managedCutoverQueueSQL+`)`).Scan(&version, &unsettled)
	return
}

const managedCutoverQueueSQL = `SELECT
    (SELECT count(*) FROM most_blast_recipient
      WHERE status IN ('queued','waiting','sending'))
    + (SELECT count(*) FROM most_blast_recipient r
       WHERE r.status='accepted'
         AND NOT (
           SELECT count(*)=1 AND COALESCE(sum(it.send_status='uncertain'),0)=1
           FROM most_item it
           WHERE r.item_native_id<>'' AND it.native_id=r.item_native_id
             AND it.conversation_id=r.conversation_id)
         AND NOT (
           SELECT count(*)=1 AND COALESCE(sum(it.send_status IN ('sent','delivered','read','failed')),0)=1
           FROM most_item it
           WHERE r.item_native_id<>'' AND it.native_id=r.item_native_id
             AND it.conversation_id=r.conversation_id
             AND NOT EXISTS (
               SELECT 1 FROM most_blast_route br
               WHERE br.recipient_id=r.id AND br.account_id<>it.account_id
             )))
    + (SELECT count(*) FROM most_item it
       JOIN most_account a ON a.id=it.account_id
       WHERE a.network='muxchat' AND it.from_me=1
         AND it.kind='message' AND it.relation_type=''
         AND it.send_status IN ('pending','sending'))
    + (SELECT count(*) FROM most_scheduled_send
       WHERE status='sending' OR (status='pending' AND COALESCE(error,'')=''
         AND due_ts <= CAST(strftime('%s','now') AS INTEGER)*1000 + 180000))`
