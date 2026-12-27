package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

const AnalyzerBatchLimit = 20
const IncomingBatchInputLimit = 6
const IncomingBudgetScope = "incoming"
const analyzerArrivalCursorScope = "analyzer.arrival_cursor"

type AnalyzerChat struct {
	ID      int64  `json:"id"`
	Account string `json:"account"`
	Native  string `json:"native"`
}

type AnalyzerRef struct {
	ItemID, ConversationID int64
	Fingerprint            string
}

type AnalyzerBatch struct {
	ID, Generation int64
	Profile        string
	Refs           []AnalyzerRef
	targeted       bool
	maxInputs      int
	incoming       bool
	owned          map[int64]analyzerOwnedSource
}

type analyzerArrivalCursor struct {
	FirstTS int64 `json:"ts"`
	ItemID  int64 `json:"id"`
}

func readAnalyzerArrivalCursor(ctx context.Context, tx *sql.Tx, profile string) (analyzerArrivalCursor, error) {
	var cursor analyzerArrivalCursor
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT value FROM most_pref WHERE scope=? AND key=?`, analyzerArrivalCursorScope, profile).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return cursor, nil
	}
	if err != nil {
		return cursor, err
	}
	if json.Unmarshal([]byte(raw), &cursor) != nil || cursor.FirstTS <= 0 || cursor.ItemID <= 0 {
		cursor = analyzerArrivalCursor{}
	}
	return cursor, nil
}

func (s *Store) activeAnalyzerScope(ctx context.Context, profile string) (AnalyzerScope, error) {
	var active string
	err := s.queryer().QueryRowContext(ctx, `SELECT COALESCE(
		NULLIF((SELECT value FROM most_pref WHERE scope='' AND key='profile.active'),''),?)`, GlobalProfile).Scan(&active)
	if err != nil {
		return AnalyzerScope{}, err
	}
	if active != profile {
		return AnalyzerScope{}, ErrInboxFollowupProfile
	}
	return s.AnalyzerScope(ctx, profile)
}

// SetAnalyzerEnabled pauses or resumes automatic work for the expected active profile.
func (s *Store) SetAnalyzerEnabled(ctx context.Context, profile string, generation int64, enabled bool) error {
	return s.SetAnalyzerProviderEnabled(ctx, profile, generation, enabled, "")
}

// SetAnalyzerProviderEnabled records a profile's exact provider approval with its enabled state.
func (s *Store) SetAnalyzerProviderEnabled(ctx context.Context, profile string, generation int64, enabled bool, approval string) error {
	if !enabled {
		approval = ""
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	scope, err := analyzerTxStore(s, tx).activeAnalyzerScope(ctx, profile)
	if err != nil {
		return err
	}
	if scope.Generation != generation {
		return ErrAnalyzerScopeChanged
	}
	if scope.Enabled == enabled && scope.Approval == approval {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO most_analyzer_scope(profile_id,generation,chats,enabled)
		VALUES (?,1,'[]',?) ON CONFLICT(profile_id) DO UPDATE SET
		generation=generation+1,enabled=excluded.enabled,
		last_arrival_ts=CASE WHEN enabled=excluded.enabled THEN last_arrival_ts ELSE 0 END,
		fast_until=CASE WHEN enabled=excluded.enabled THEN fast_until ELSE 0 END,
		backoff_delay=CASE WHEN enabled=excluded.enabled THEN backoff_delay ELSE 0 END,
		backoff_until=CASE WHEN enabled=excluded.enabled THEN backoff_until ELSE 0 END`,
		profile, enabled); err != nil {
		return err
	}
	if err := setPref(ctx, tx, analyzerProviderApprovalScope, profile, approval); err != nil {
		return err
	}
	if !enabled {
		if _, err := tx.ExecContext(ctx, `DELETE FROM most_analyzer_ref WHERE profile_id=? AND pending=1`, profile); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM most_pref WHERE scope=? AND key=?`, analyzerArrivalCursorScope, profile); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// QueueAnalyzerRef records a committed live revision in the expected active scope.
// An edit can supersede an existing reference but cannot bring an old item into the queue.
func (s *Store) QueueAnalyzerRef(ctx context.Context, profile string, generation int64, ref AnalyzerRef, now int64, edit bool) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	scope, err := analyzerTxStore(s, tx).activeAnalyzerScope(ctx, profile)
	if err != nil {
		return err
	}
	if scope.Generation != generation {
		return ErrAnalyzerScopeChanged
	}
	if !scope.Enabled {
		return nil
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO most_analyzer_ref(profile_id,item_id,conversation_id,fingerprint,first_ts,last_ts)
		SELECT ?,?,?,?,?,? WHERE (?=0 OR EXISTS(
			SELECT 1 FROM most_analyzer_ref WHERE profile_id=? AND item_id=? AND conversation_id=?))
		ON CONFLICT(profile_id,item_id) DO UPDATE SET fingerprint=excluded.fingerprint,
		first_ts=CASE WHEN most_analyzer_ref.pending=1 THEN most_analyzer_ref.first_ts ELSE excluded.first_ts END,
		last_ts=excluded.last_ts,pending=1,proposal=''
		WHERE most_analyzer_ref.conversation_id=excluded.conversation_id AND most_analyzer_ref.fingerprint<>excluded.fingerprint`,
		profile, ref.ItemID, ref.ConversationID, ref.Fingerprint, now, now, edit, profile, ref.ItemID, ref.ConversationID)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil || changed == 0 {
		return err
	}
	if profile == GlobalProfile {
		var sharedScope string
		err := tx.QueryRowContext(ctx, `SELECT scope_id FROM most_analyzer_owner_source WHERE item_id=? AND fingerprint=?`, ref.ItemID, ref.Fingerprint).Scan(&sharedScope)
		if err == nil {
			if err := mergeAnalyzerOwnerPending(ctx, tx, sharedScope); err != nil {
				return err
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	// A real arrival after quiet opens one fixed fast window. Replays do not move either clock.
	if _, err := tx.ExecContext(ctx, `INSERT INTO most_analyzer_scope(profile_id,generation,chats,last_arrival_ts,fast_until)
		VALUES (?,0,'[]',?,?) ON CONFLICT(profile_id) DO UPDATE SET
		last_arrival_ts=max(last_arrival_ts,excluded.last_arrival_ts),
		fast_until=CASE WHEN last_arrival_ts=0 OR excluded.last_arrival_ts-last_arrival_ts>=? THEN excluded.fast_until ELSE fast_until END,
		backoff_delay=CASE WHEN last_arrival_ts=0 OR excluded.last_arrival_ts-last_arrival_ts>=? THEN 0 ELSE backoff_delay END,
		backoff_until=CASE WHEN last_arrival_ts=0 OR excluded.last_arrival_ts-last_arrival_ts>=? THEN 0 ELSE backoff_until END`,
		profile, now, now+analyzerFastWait, analyzerQuietGap, analyzerQuietGap, analyzerQuietGap); err != nil {
		return err
	}
	return tx.Commit()
}

func analyzerTxStore(s *Store, tx *sql.Tx) *Store {
	return &Store{readTx: tx, fts5: s.fts5, mentions: s.mentions}
}

const (
	analyzerFastWait = int64(5 * time.Second / time.Millisecond)
	analyzerQuietGap = int64(8 * time.Hour / time.Millisecond)
	incomingQuietGap = int64(750 * time.Millisecond / time.Millisecond)
	incomingMaxWait  = int64(2 * time.Second / time.Millisecond)
)

// AnalyzerNextWindow reports the next ordinary batch window, or zero when there is no work.
func (s *Store) AnalyzerNextWindow(ctx context.Context, profile string) (int64, error) {
	return analyzerNextWindow(ctx, s.queryer(), profile, false, false)
}

// AnalyzerManualWindow skips automatic timing while preserving the last reservation.
func (s *Store) AnalyzerManualWindow(ctx context.Context, profile string) (int64, error) {
	return analyzerNextWindow(ctx, s.queryer(), profile, true, false)
}

func (s *Store) IncomingNextWindow(ctx context.Context, profile string, manual bool) (int64, error) {
	return analyzerNextWindow(ctx, s.queryer(), profile, manual, true)
}

// analyzerNextWindow is shared by the reservation and Activity readback.
func analyzerNextWindow(ctx context.Context, q readQueryer, profile string, manual, incoming bool) (int64, error) {
	var first, last sql.NullInt64
	var fastUntil, backoffUntil, reservedUntil, sharedReadyAt int64
	err := q.QueryRowContext(ctx, `SELECT
		(SELECT min(first_ts) FROM most_analyzer_ref AS ref WHERE profile_id=scope.profile_id AND pending=1`+analyzerRunnableArrivals+`),
		(SELECT max(last_ts) FROM most_analyzer_ref AS ref WHERE profile_id=scope.profile_id AND pending=1`+analyzerRunnableArrivals+`),
		fast_until,backoff_until,
		COALESCE((SELECT max(hold_until,started_ts+?) FROM most_analyzer_run
			WHERE profile_id=scope.profile_id ORDER BY id DESC LIMIT 1),0),
		COALESCE((SELECT min(`+analyzerArrivalReadyAt+`) FROM most_analyzer_ref AS ref WHERE profile_id=scope.profile_id AND pending=1`+analyzerRunnableArrivals+`),0)
		FROM most_analyzer_scope AS scope WHERE profile_id=? AND enabled=1`, analyzerReservationSpacing(incoming), profile).
		Scan(&first, &last, &fastUntil, &backoffUntil, &reservedUntil, &sharedReadyAt)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil || !first.Valid {
		return 0, err
	}
	if manual {
		return max(first.Int64, reservedUntil, sharedReadyAt), nil
	}
	if incoming {
		return max(min(last.Int64+incomingQuietGap, first.Int64+incomingMaxWait), reservedUntil, sharedReadyAt), nil
	}
	arrivalWindow := min(last.Int64+30000, first.Int64+120000)
	if fastUntil != 0 {
		arrivalWindow = fastUntil
	}
	return max(arrivalWindow, backoffUntil, reservedUntil, sharedReadyAt), nil
}

func analyzerReservationSpacing(incoming bool) int64 {
	if incoming {
		return incomingMaxWait
	}
	return 30_000
}

// ReserveAnalyzerBatch claims an eligible ordinary batch before examining its sources.
func (s *Store) ReserveAnalyzerBatch(ctx context.Context, profile string, now time.Time) (AnalyzerBatch, error) {
	return s.reserveAnalyzerArrival(ctx, profile, now, false, 0, false)
}

func (s *Store) ReserveManualAnalyzerBatch(ctx context.Context, profile string, now time.Time) (AnalyzerBatch, error) {
	return s.reserveAnalyzerArrival(ctx, profile, now, true, 0, false)
}

// ReserveBoundedAnalyzerArrival scans a batch for one on-device source and deterministic checks.
func (s *Store) ReserveBoundedAnalyzerArrival(ctx context.Context, profile string, now time.Time, manual bool) (AnalyzerBatch, error) {
	return s.reserveAnalyzerArrival(ctx, profile, now, manual, 1, false)
}

func (s *Store) ReserveIncomingBatch(ctx context.Context, profile string, now time.Time, manual bool) (AnalyzerBatch, error) {
	return s.reserveAnalyzerArrival(ctx, profile, now, manual, IncomingBatchInputLimit, true)
}

func (s *Store) reserveAnalyzerArrival(ctx context.Context, profile string, now time.Time, manual bool, maxInputs int, incoming bool) (AnalyzerBatch, error) {
	b := AnalyzerBatch{Profile: profile, maxInputs: maxInputs, incoming: incoming}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return b, err
	}
	defer tx.Rollback()
	next, err := analyzerNextWindow(ctx, tx, profile, manual, incoming)
	if err != nil || next == 0 || now.UnixMilli() < next {
		return b, err
	}
	reader := analyzerTxStore(s, tx)
	scope, err := reader.activeAnalyzerScope(ctx, profile)
	if err != nil || !scope.Enabled {
		return b, err
	}
	b.Generation = scope.Generation
	if !incoming {
		calls, err := reader.LegacyAnalyzerCalls(ctx, profile, now.Format(time.DateOnly))
		if err != nil || calls >= 8 {
			return b, err
		}
	}
	var cursor analyzerArrivalCursor
	if maxInputs != 0 {
		cursor, err = readAnalyzerArrivalCursor(ctx, tx, profile)
		if err != nil {
			return b, err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT item_id,conversation_id,fingerprint
		FROM most_analyzer_ref AS ref JOIN most_analyzer_scope AS scope ON scope.profile_id=ref.profile_id
		WHERE ref.profile_id=? AND pending=1`+analyzerRunnableArrivals+` AND `+analyzerArrivalReadyAt+`<=?
		ORDER BY CASE WHEN NOT ? AND scope.fast_until>0 AND ref.first_ts>=scope.fast_until-? THEN 0 ELSE 1 END,
		(ref.first_ts,ref.item_id)<=(?,?), ref.first_ts,ref.item_id LIMIT ?`,
		profile, now.UnixMilli(), incoming, analyzerFastWait, cursor.FirstTS, cursor.ItemID, AnalyzerBatchLimit)
	if err != nil {
		return b, err
	}
	for rows.Next() {
		var r AnalyzerRef
		if err := rows.Scan(&r.ItemID, &r.ConversationID, &r.Fingerprint); err != nil {
			rows.Close()
			return b, err
		}
		b.Refs = append(b.Refs, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return b, err
	}
	if err := selectAnalyzerOwnedSources(ctx, tx, &b); err != nil {
		return b, err
	}
	if err := filterKnownAnalyzerReceipts(ctx, tx, &b); err != nil {
		return b, err
	}
	if len(b.Refs) == 0 {
		return b, tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, `UPDATE most_analyzer_scope SET fast_until=0 WHERE profile_id=? AND fast_until<>0`, profile); err != nil {
		return b, err
	}
	return reserveAnalyzerBatch(ctx, tx, b, now)
}

// ReserveAnalyzerTriggerBatch shares the regular Analyzer lease and daily call ledger.
// A targeted occurrence has its own due time and does not advance ordinary backoff.
func (s *Store) ReserveAnalyzerTriggerBatch(ctx context.Context, profile string, now time.Time) (AnalyzerBatch, error) {
	return s.ReserveAnalyzerTriggerSourceBatch(ctx, profile, now, nil)
}

func (s *Store) ReserveAnalyzerTriggerSourceBatch(ctx context.Context, profile string, now time.Time, refs []AnalyzerRef) (AnalyzerBatch, error) {
	b := AnalyzerBatch{Profile: profile, targeted: true, Refs: slices.Clone(refs)}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return b, err
	}
	defer tx.Rollback()
	reader := analyzerTxStore(s, tx)
	scope, err := reader.activeAnalyzerScope(ctx, profile)
	if err != nil || !scope.Enabled {
		return b, err
	}
	b.Generation = scope.Generation
	var waitUntil int64
	err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT max(hold_until,started_ts+30000)
		FROM most_analyzer_run WHERE profile_id=? ORDER BY id DESC LIMIT 1),0)`, profile).Scan(&waitUntil)
	if err != nil || now.UnixMilli() < waitUntil {
		return b, err
	}
	calls, err := reader.LegacyAnalyzerCalls(ctx, profile, now.Format(time.DateOnly))
	if err != nil || calls >= 8 {
		return b, err
	}
	if err := selectAnalyzerOwnedSources(ctx, tx, &b); err != nil {
		return b, err
	}
	if err := filterKnownAnalyzerReceipts(ctx, tx, &b); err != nil {
		return b, err
	}
	if len(b.Refs) != len(refs) {
		return b, tx.Commit()
	}
	return reserveAnalyzerBatch(ctx, tx, b, now)
}

func reserveAnalyzerBatch(ctx context.Context, tx *sql.Tx, b AnalyzerBatch, now time.Time) (AnalyzerBatch, error) {
	result, err := tx.ExecContext(ctx, `INSERT INTO most_analyzer_run(profile_id,day,started_ts,hold_until) VALUES (?,?,?,?)`,
		b.Profile, now.Format(time.DateOnly), now.UnixMilli(), now.Add(2*time.Minute).UnixMilli())
	if err != nil {
		return b, err
	}
	b.ID, err = result.LastInsertId()
	if err != nil {
		return b, err
	}
	return b, tx.Commit()
}

// ChargeAnalyzerCall consumes the daily slot just before a local invocation.
func (s *Store) ChargeAnalyzerCall(ctx context.Context, b AnalyzerBatch, now time.Time) (bool, error) {
	return s.ChargeAnalyzerSourceCall(ctx, b, now, b.Refs)
}

// ChargeAnalyzerSourceCall claims only the exact inputs that will reach the model.
func (s *Store) ChargeAnalyzerSourceCall(ctx context.Context, b AnalyzerBatch, now time.Time, refs []AnalyzerRef) (bool, error) {
	return s.chargeAnalyzerSourceCall(ctx, b, now, refs, nil)
}

// ChargeIncomingSourceCall commits the incoming budget, source consumption and ownership
// receipts in one transaction before the first provider request can leave the device.
func (s *Store) ChargeIncomingSourceCall(ctx context.Context, b AnalyzerBatch, now time.Time, refs []AnalyzerRef,
	reserve func(context.Context, *sql.Tx) error,
) (bool, error) {
	if !b.incoming || reserve == nil {
		return false, nil
	}
	return s.chargeAnalyzerSourceCall(ctx, b, now, refs, reserve)
}

func (s *Store) chargeAnalyzerSourceCall(ctx context.Context, b AnalyzerBatch, now time.Time, refs []AnalyzerRef,
	reserve func(context.Context, *sql.Tx) error,
) (bool, error) {
	if b.incoming && reserve == nil {
		return false, nil
	}
	if b.maxInputs != 0 && (len(refs) == 0 || len(refs) > b.maxInputs) {
		return false, nil
	}
	lastRef := -1
	for _, ref := range refs {
		index := slices.Index(b.Refs, ref)
		if index <= lastRef {
			return false, nil
		}
		lastRef = index
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	scope, err := analyzerTxStore(s, tx).activeAnalyzerScope(ctx, b.Profile)
	if errors.Is(err, ErrInboxFollowupProfile) {
		return false, nil
	}
	if err != nil || !scope.Enabled || scope.Generation != b.Generation {
		return false, err
	}
	owned, err := verifyAnalyzerOwnedSources(ctx, tx, b, refs)
	if errors.Is(err, ErrAnalyzerOwnershipFence) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	day := now.Format(time.DateOnly)
	if !b.incoming {
		calls, err := analyzerTxStore(s, tx).LegacyAnalyzerCalls(ctx, b.Profile, day)
		if err != nil || calls >= 8 {
			return false, err
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE most_analyzer_run SET charged=1 WHERE id=? AND profile_id=? AND hold_until>? AND charged=0 AND day=?`,
		b.ID, b.Profile, now.UnixMilli(), day)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		return false, err
	}
	if b.maxInputs != 0 {
		for _, ref := range refs {
			var pending bool
			err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM most_analyzer_ref
				WHERE profile_id=? AND item_id=? AND conversation_id=? AND fingerprint=? AND pending=1)`,
				b.Profile, ref.ItemID, ref.ConversationID, ref.Fingerprint).Scan(&pending)
			if err != nil || !pending {
				return false, err
			}
		}
		ref := refs[len(refs)-1]
		result, err := tx.ExecContext(ctx, `INSERT INTO most_pref(scope,key,value,updated_ts)
			SELECT ?,?,json_object('ts',first_ts,'id',item_id),? FROM most_analyzer_ref
			WHERE profile_id=? AND item_id=? AND conversation_id=? AND fingerprint=? AND pending=1
			ON CONFLICT(scope,key) DO UPDATE SET value=excluded.value,updated_ts=excluded.updated_ts`,
			analyzerArrivalCursorScope, b.Profile, now.UnixMilli(), b.Profile, ref.ItemID, ref.ConversationID, ref.Fingerprint)
		if err != nil {
			return false, err
		}
		if changed, err := result.RowsAffected(); err != nil || changed != 1 {
			return false, err
		}
	}
	if b.incoming {
		for _, ref := range refs {
			_, err := tx.ExecContext(ctx, `UPDATE most_analyzer_ref SET pending=0 WHERE profile_id=? AND item_id=? AND fingerprint=?`,
				b.Profile, ref.ItemID, ref.Fingerprint)
			if err != nil {
				return false, err
			}
		}
	}
	if err := insertAnalyzerOwnedAttempts(ctx, tx, b, owned); errors.Is(err, ErrAnalyzerOwnershipFence) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if !b.targeted && !b.incoming {
		// A new quiet-gap arrival can open a fresh fast window after an older batch was reserved.
		if _, err := tx.ExecContext(ctx, `UPDATE most_analyzer_scope SET
			backoff_delay=max(120000,min(backoff_delay*2,3600000)),
			backoff_until=(SELECT started_ts FROM most_analyzer_run WHERE id=?)+max(120000,min(backoff_delay*2,3600000))
			WHERE profile_id=? AND fast_until=0`, b.ID, b.Profile); err != nil {
			return false, err
		}
	}
	if err := chargeAnalyzerOwnedScopes(ctx, tx, b, now, owned); errors.Is(err, ErrAnalyzerOwnershipFence) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if reserve != nil {
		if err := reserve(ctx, tx); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) AnalyzerEditedItem(ctx context.Context, conversationID int64, nativeID string) (*Item, error) {
	item, err := scanItem(s.queryer().QueryRowContext(ctx, `SELECT `+itemCols+itemFrom+`
  WHERE it.conversation_id=? AND it.native_id=? AND EXISTS(SELECT 1 FROM most_analyzer_ref WHERE item_id=it.id)`, conversationID, nativeID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (s *Store) ReleaseAnalyzerBatch(ctx context.Context, b AnalyzerBatch) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE most_analyzer_run SET hold_until=0 WHERE id=? AND profile_id=?`, b.ID, b.Profile); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE most_analyzer_owner_receipt SET state='uncertain' WHERE run_id=? AND state='attempted'`, b.ID); err != nil {
		return err
	}
	return tx.Commit()
}

type AnalyzerDecision struct {
	Ref AnalyzerRef
	// Proposal is validated typed output, or empty for a terminal no-op.
	Proposal string
}

// FinishAnalyzerBatch verifies the permission epoch and checks each live source within the same
// SQLite transaction that checkpoints the consumed revision.
func (s *Store) FinishAnalyzerBatch(ctx context.Context, b AnalyzerBatch, now int64, decisions []AnalyzerDecision, modelInvoked bool,
	validate func(*Store, AnalyzerDecision) (bool, error)) error {
	return s.finishAnalyzerBatch(ctx, b, now, decisions, modelInvoked, true, validate)
}

// CheckIncomingBatch verifies that the reserved revisions remain under this device's live lease.
func (s *Store) CheckIncomingBatch(ctx context.Context, b AnalyzerBatch, now int64, refs []AnalyzerRef) error {
	q := s.queryer()
	scope, err := s.activeAnalyzerScope(ctx, b.Profile)
	if err != nil {
		return err
	}
	if !scope.Enabled || scope.Generation != b.Generation {
		return ErrAnalyzerScopeChanged
	}
	var live bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM most_analyzer_run
		WHERE id=? AND profile_id=? AND hold_until>?)`, b.ID, b.Profile, now).Scan(&live); err != nil {
		return err
	}
	if !live {
		return ErrAnalyzerScopeChanged
	}
	_, err = verifyAnalyzerOwnedSources(ctx, q, b, refs)
	return err
}

// FinishIncomingBatch checkpoints the queued inputs without producing legacy classifier outcomes.
func (s *Store) FinishIncomingBatch(ctx context.Context, b AnalyzerBatch, now int64, refs []AnalyzerRef,
	validate func(*Store) error, replies ...IncomingReplySuggestion) error {
	decisions := make([]AnalyzerDecision, 0, len(refs))
	for _, ref := range refs {
		decisions = append(decisions, AnalyzerDecision{Ref: ref})
	}
	return s.finishAnalyzerBatch(ctx, b, now, decisions, false, false, func(reader *Store, d AnalyzerDecision) (bool, error) {
		if err := validate(reader); err != nil {
			return false, err
		}
		for _, reply := range replies {
			if reply.Ref == d.Ref {
				return true, reader.saveIncomingReply(ctx, b, now, reply)
			}
		}
		return true, nil
	})
}

func (s *Store) finishAnalyzerBatch(ctx context.Context, b AnalyzerBatch, now int64, decisions []AnalyzerDecision, modelInvoked, recordLegacy bool,
	validate func(*Store, AnalyzerDecision) (bool, error)) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var generation int64
	err = tx.QueryRowContext(ctx, `SELECT generation FROM most_analyzer_scope WHERE profile_id=? AND EXISTS(
 SELECT 1 FROM most_analyzer_run WHERE id=? AND profile_id=? AND hold_until>? AND
 id=(SELECT max(id) FROM most_analyzer_run WHERE profile_id=?))`, b.Profile, b.ID, b.Profile, now, b.Profile).Scan(&generation)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || generation != b.Generation {
		return err
	}
	view := analyzerTxStore(s, tx)
	if !recordLegacy {
		scope, err := view.activeAnalyzerScope(ctx, b.Profile)
		if err != nil {
			return err
		}
		if !scope.Enabled || scope.Generation != b.Generation {
			return ErrAnalyzerScopeChanged
		}
	}
	var proposed, noops, rejected []AnalyzerRef
	for _, d := range decisions {
		if _, err := verifyAnalyzerOwnedSources(ctx, tx, b, []AnalyzerRef{d.Ref}); err != nil {
			return err
		}
		allowed, err := validate(view, d)
		if err != nil {
			return err
		}
		if !allowed {
			d.Proposal = ""
		}
		result, err := tx.ExecContext(ctx, `UPDATE most_analyzer_ref SET pending=0,proposal=?
   WHERE profile_id=? AND item_id=? AND conversation_id=? AND fingerprint=? AND pending=1`,
			d.Proposal, b.Profile, d.Ref.ItemID, d.Ref.ConversationID, d.Ref.Fingerprint)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		switch {
		case changed == 0 || !allowed:
			rejected = append(rejected, d.Ref)
		case d.Proposal == "":
			noops = append(noops, d.Ref)
		default:
			proposed = append(proposed, d.Ref)
		}
	}
	var entries []AnalyzerActivity
	for _, group := range []struct {
		phase, reason string
		refs          []AnalyzerRef
	}{
		{"proposal", "needs_user_review", proposed}, {"noop", "no_action", noops}, {"rejected", "stale_or_ineligible", rejected},
	} {
		if recordLegacy && len(group.refs) > 0 {
			entries = append(entries, AnalyzerActivity{TS: now, RunID: b.ID, Phase: group.phase, Reason: group.reason, Refs: group.refs, ModelInvoked: modelInvoked})
		}
	}
	if err := appendAnalyzerActivity(ctx, tx, b.Profile, entries...); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE most_analyzer_owner_receipt SET state='processed' WHERE run_id=? AND state='attempted'`, b.ID); err != nil {
		return err
	}
	return tx.Commit()
}
