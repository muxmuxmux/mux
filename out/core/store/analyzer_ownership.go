package store

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

const analyzerOwnershipSchema = `
CREATE TABLE most_analyzer_owner_scope (
 account_id TEXT PRIMARY KEY,
 scope_id TEXT NOT NULL UNIQUE,
 local_pin TEXT NOT NULL,
 peer_pin TEXT NOT NULL,
 owner_pin TEXT NOT NULL,
 epoch INTEGER NOT NULL CHECK(epoch>0),
 phase TEXT NOT NULL CHECK(phase IN ('staged','active','fenced')),
 verified INTEGER NOT NULL DEFAULT 0 CHECK(verified IN (0,1)),
 budget_day TEXT NOT NULL DEFAULT '', budget_used INTEGER NOT NULL DEFAULT 0 CHECK(budget_used BETWEEN 0 AND 8),
 resume_after INTEGER NOT NULL DEFAULT 0,
 checkpoint_seq INTEGER NOT NULL DEFAULT 0 CHECK(checkpoint_seq>=0),
 cutover_ts INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE most_analyzer_owner_receipt (
 scope_id TEXT NOT NULL REFERENCES most_analyzer_owner_scope(scope_id),
 source_key TEXT NOT NULL,
 workload TEXT NOT NULL CHECK(workload IN ('arrival','arrival_trigger')),
 state TEXT NOT NULL CHECK(state IN ('attempted','processed','uncertain')),
 item_id INTEGER,
 run_id INTEGER,
 epoch INTEGER NOT NULL CHECK(epoch>0),
 PRIMARY KEY(scope_id,source_key,workload)
);
CREATE INDEX most_analyzer_owner_receipt_run ON most_analyzer_owner_receipt(run_id);
CREATE INDEX most_analyzer_owner_receipt_item ON most_analyzer_owner_receipt(item_id,workload);
CREATE TABLE most_analyzer_owner_source (
 item_id INTEGER PRIMARY KEY REFERENCES most_item(id) ON DELETE CASCADE,
 scope_id TEXT NOT NULL REFERENCES most_analyzer_owner_scope(scope_id),
 source_key TEXT NOT NULL,
 fingerprint TEXT NOT NULL
);
CREATE TABLE most_analyzer_owner_handoff (
 scope_id TEXT NOT NULL REFERENCES most_analyzer_owner_scope(scope_id),
 epoch INTEGER NOT NULL,
 checkpoint TEXT NOT NULL,
 PRIMARY KEY(scope_id,epoch)
);
CREATE TABLE most_analyzer_owner_waiting (
 scope_id TEXT NOT NULL REFERENCES most_analyzer_owner_scope(scope_id),
 source_key TEXT NOT NULL,
 first_ts INTEGER NOT NULL,
 last_ts INTEGER NOT NULL,
 PRIMARY KEY(scope_id,source_key)
);
`

var (
	ErrAnalyzerOwnershipScope     = errors.New("the shared Analyzer source is not verified")
	ErrAnalyzerOwnershipFence     = errors.New("the shared Analyzer source is owned by another device or fenced")
	errAnalyzerOwnerSourceChanged = fmt.Errorf("%w: source changed", ErrAnalyzerOwnershipFence)
)

type AnalyzerOwnerBinding struct {
	AccountID, ScopeID, LocalPin, PeerPin, OwnerPin string
	Epoch                                           int64
}

func (b AnalyzerOwnerBinding) valid() bool {
	return b.AccountID != "" && deviceSyncHex(b.ScopeID, 64) && deviceSyncHex(b.LocalPin, 64) && deviceSyncHex(b.PeerPin, 64) &&
		b.LocalPin != b.PeerPin && (b.OwnerPin == b.LocalPin || b.OwnerPin == b.PeerPin) && b.Epoch > 0
}

// AnalyzerSharedAccount accepts the direct provider principal format. Transport consent must
// additionally verify the same authenticated principal and persist the exact paired pins.
func AnalyzerSharedAccount(account *Account) bool {
	if account == nil || account.Kind != "chat" ||
		account.BridgeID != account.Network || account.ID != account.BridgeID+":"+account.LoginID || account.PeerDeviceID != "" ||
		len(account.LoginID) == 0 || len(account.LoginID) > 20 || account.LoginID[0] == '0' {
		return false
	}
	switch account.Network {
	case "telegram":
		return strings.IndexFunc(account.LoginID, func(r rune) bool { return r < '0' || r > '9' }) == -1
	case "discord":
		id, err := strconv.ParseUint(account.LoginID, 10, 64)
		return err == nil && id > 0 && strconv.FormatUint(id, 10) == account.LoginID
	default:
		return false
	}
}

// StageAnalyzerOwner installs a fence for one user-confirmed, authenticated shared account.
// The chosen owner remains staged until it verifies the companion's durable fence receipt.
func (s *Store) StageAnalyzerOwner(ctx context.Context, b AnalyzerOwnerBinding, now int64) error {
	if !b.valid() || b.Epoch != 1 || now <= 0 {
		return ErrAnalyzerOwnershipScope
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	account, err := analyzerTxStore(s, tx).GetAccount(ctx, b.AccountID)
	if err != nil {
		return err
	}
	if !AnalyzerSharedAccount(account) {
		return ErrAnalyzerOwnershipScope
	}
	stored, phase, err := readAnalyzerOwner(ctx, tx, b.AccountID)
	if err == nil {
		if stored == b && phase == "staged" {
			return tx.Commit()
		}
		return ErrAnalyzerOwnershipFence
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var busy bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM most_analyzer_run WHERE hold_until>?)`, now).Scan(&busy); err != nil {
		return err
	}
	if busy {
		return ErrAnalyzerOwnershipFence
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO most_analyzer_owner_scope(account_id,scope_id,local_pin,peer_pin,owner_pin,epoch,phase)
		VALUES(?,?,?,?,?,?,'staged')`, b.AccountID, b.ScopeID, b.LocalPin, b.PeerPin, b.OwnerPin, b.Epoch); err != nil {
		return err
	}
	actual, phase, err := readAnalyzerOwner(ctx, tx, b.AccountID)
	if err != nil {
		return err
	}
	if actual != b || phase != "staged" {
		return ErrAnalyzerOwnershipFence
	}
	return tx.Commit()
}

func readAnalyzerOwner(ctx context.Context, q readQueryer, account string) (AnalyzerOwnerBinding, string, error) {
	binding := AnalyzerOwnerBinding{AccountID: account}
	var phase string
	err := q.QueryRowContext(ctx, `SELECT scope_id,local_pin,peer_pin,owner_pin,epoch,phase FROM most_analyzer_owner_scope WHERE account_id=?`, account).
		Scan(&binding.ScopeID, &binding.LocalPin, &binding.PeerPin, &binding.OwnerPin, &binding.Epoch, &phase)
	return binding, phase, err
}

// AnalyzerOwnerFence is accepted only from the authenticated peer matching FencedPin.
// Its digest and scope are carried in the separate, verified ownership exchange.
type AnalyzerOwnerFence struct {
	ScopeID, FencedPin, NextOwnerPin string
	Epoch                            int64
}

func (s *Store) ActivateInitialAnalyzerOwner(ctx context.Context, b AnalyzerOwnerBinding, fence AnalyzerOwnerFence, now int64) error {
	if !b.valid() || b.Epoch != 1 || b.LocalPin != b.OwnerPin || now <= 0 ||
		fence != (AnalyzerOwnerFence{ScopeID: b.ScopeID, FencedPin: b.PeerPin, NextOwnerPin: b.LocalPin, Epoch: 1}) {
		return ErrAnalyzerOwnershipFence
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE most_analyzer_owner_scope SET phase='active',verified=1,
		cutover_ts=CASE WHEN cutover_ts=0 THEN ? ELSE cutover_ts END WHERE account_id=? AND scope_id=?
		AND local_pin=? AND peer_pin=? AND owner_pin=? AND epoch=1 AND phase IN ('staged','active')`,
		now, b.AccountID, b.ScopeID, b.LocalPin, b.PeerPin, b.OwnerPin)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err == nil && rows != 1 {
		return ErrAnalyzerOwnershipFence
	}
	return err
}

type analyzerOwnedSource struct {
	AnalyzerOwnerBinding
	Key    string
	ItemID int64
}

const analyzerRunnableArrivals = ` AND NOT EXISTS (
 SELECT 1 FROM most_item i JOIN most_analyzer_owner_scope o ON o.account_id=i.account_id
 WHERE i.id=ref.item_id AND (ref.profile_id<>'global' OR o.phase<>'active' OR o.local_pin<>o.owner_pin OR o.verified=0 OR i.ts<o.cutover_ts
 OR NOT EXISTS (SELECT 1 FROM most_analyzer_owner_source p WHERE p.item_id=i.id AND p.scope_id=o.scope_id AND p.fingerprint=ref.fingerprint))
) AND NOT EXISTS (
 SELECT 1 FROM most_item i JOIN most_analyzer_owner_scope o ON o.account_id=i.account_id
 JOIN most_analyzer_owner_receipt a ON a.scope_id=o.scope_id AND a.item_id=i.id AND a.workload='arrival'
 WHERE ref.profile_id='global' AND i.id=ref.item_id
)`

const analyzerOwnedBudgetReadyAt = `coalesce(unixepoch(o.budget_day,CASE WHEN o.budget_used>=8 THEN '+1 day' ELSE '+0 day' END)*1000,0)`

const analyzerArrivalReadyAt = `coalesce((SELECT max(o.resume_after,` + analyzerOwnedBudgetReadyAt + `) FROM most_item i
	JOIN most_analyzer_owner_scope o ON o.account_id=i.account_id WHERE i.id=ref.item_id),0)`

const analyzerRunnableTriggers = ` AND NOT EXISTS (
 SELECT 1 FROM most_item i JOIN most_analyzer_owner_scope o ON o.account_id=i.account_id
 WHERE i.id=r.source_item_id AND (f.profile_id<>'global' OR o.phase<>'active' OR o.local_pin<>o.owner_pin OR o.verified=0 OR i.ts<o.cutover_ts
 OR NOT EXISTS (SELECT 1 FROM most_analyzer_owner_source p WHERE p.item_id=i.id AND p.scope_id=o.scope_id AND p.fingerprint=r.source_fingerprint))
) AND NOT EXISTS (
 SELECT 1 FROM most_item i JOIN most_analyzer_owner_scope o ON o.account_id=i.account_id
 JOIN most_analyzer_owner_receipt a ON a.scope_id=o.scope_id AND a.item_id=i.id AND a.workload='arrival_trigger'
 WHERE f.profile_id='global' AND i.id=r.source_item_id
) AND NOT EXISTS (
 SELECT 1 FROM most_item i JOIN most_analyzer_owner_scope o ON o.account_id=i.account_id
 WHERE i.id=r.source_item_id AND ` + analyzerOwnedBudgetReadyAt + `>?
)`

func selectAnalyzerOwnedSources(ctx context.Context, tx *sql.Tx, batch *AnalyzerBatch) error {
	remaining := batch.Refs[:0]
	for _, ref := range batch.Refs {
		source, err := analyzerOwnershipSource(ctx, tx, batch.Profile, ref)
		if errors.Is(err, errAnalyzerOwnerSourceChanged) {
			if _, err := tx.ExecContext(ctx, `UPDATE most_analyzer_owner_source SET fingerprint='' WHERE item_id=? AND fingerprint=?`,
				ref.ItemID, ref.Fingerprint); err != nil {
				return err
			}
			continue
		}
		if errors.Is(err, ErrAnalyzerOwnershipFence) {
			continue
		}
		if err != nil {
			return err
		}
		remaining = append(remaining, ref)
		if source.Key != "" {
			if batch.owned == nil {
				batch.owned = make(map[int64]analyzerOwnedSource)
			}
			batch.owned[ref.ItemID] = source
		}
	}
	batch.Refs = remaining
	return nil
}

func verifyAnalyzerOwnedSources(ctx context.Context, q readQueryer, batch AnalyzerBatch, refs []AnalyzerRef) ([]analyzerOwnedSource, error) {
	var owned []analyzerOwnedSource
	for _, ref := range refs {
		if !slices.Contains(batch.Refs, ref) {
			return nil, ErrAnalyzerOwnershipFence
		}
		current, err := analyzerOwnershipSource(ctx, q, batch.Profile, ref)
		if err != nil {
			return nil, err
		}
		if current != batch.owned[ref.ItemID] {
			return nil, ErrAnalyzerOwnershipFence
		}
		if current.Key != "" {
			owned = append(owned, current)
		}
	}
	return owned, nil
}

func insertAnalyzerOwnedAttempts(ctx context.Context, tx *sql.Tx, batch AnalyzerBatch, sources []analyzerOwnedSource) error {
	workload := "arrival"
	if batch.targeted {
		workload = "arrival_trigger"
	}
	for _, source := range sources {
		result, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO most_analyzer_owner_receipt(scope_id,source_key,workload,state,item_id,run_id,epoch)
			VALUES(?,?,?,'attempted',?,?,?)`, source.ScopeID, source.Key, workload, source.ItemID, batch.ID, source.Epoch)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed != 1 {
			return ErrAnalyzerOwnershipFence
		}
	}
	return nil
}

func chargeAnalyzerOwnedScopes(ctx context.Context, tx *sql.Tx, batch AnalyzerBatch, now time.Time, sources []analyzerOwnedSource) error {
	if len(sources) == 0 {
		return nil
	}
	day := now.UTC().Format(time.DateOnly)
	var next int64
	if !batch.targeted && !batch.incoming {
		if err := tx.QueryRowContext(ctx, `SELECT backoff_until FROM most_analyzer_scope WHERE profile_id=?`, batch.Profile).Scan(&next); err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	for _, source := range sources {
		if seen[source.ScopeID] {
			continue
		}
		seen[source.ScopeID] = true
		result, err := tx.ExecContext(ctx, `UPDATE most_analyzer_owner_scope SET budget_used=CASE WHEN budget_day=? THEN budget_used+1 ELSE 1 END,
			budget_day=?,resume_after=max(resume_after,?),checkpoint_seq=checkpoint_seq+1 WHERE scope_id=? AND epoch=? AND budget_day<=?
			AND (budget_day<>? OR budget_used<8) AND (? OR resume_after<=?)`,
			day, day, next, source.ScopeID, source.Epoch, day, day, batch.targeted, now.UnixMilli())
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed != 1 {
			return ErrAnalyzerOwnershipFence
		}
	}
	return nil
}

func filterKnownAnalyzerReceipts(ctx context.Context, tx *sql.Tx, batch *AnalyzerBatch) error {
	workload := "arrival"
	if batch.targeted {
		workload = "arrival_trigger"
	}
	remaining := batch.Refs[:0]
	for _, ref := range batch.Refs {
		source, coordinated := batch.owned[ref.ItemID]
		if coordinated {
			result, err := tx.ExecContext(ctx, `UPDATE most_analyzer_owner_receipt SET item_id=?
				WHERE scope_id=? AND source_key=? AND workload=?`, ref.ItemID, source.ScopeID, source.Key, workload)
			if err != nil {
				return err
			}
			matched, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if matched != 0 {
				delete(batch.owned, ref.ItemID)
				continue
			}
		}
		remaining = append(remaining, ref)
	}
	batch.Refs = remaining
	return nil
}

func analyzerOwnershipSource(ctx context.Context, q readQueryer, profile string, ref AnalyzerRef) (analyzerOwnedSource, error) {
	var source analyzerOwnedSource
	var account string
	err := q.QueryRowContext(ctx, `SELECT i.account_id FROM most_item i JOIN most_conversation c
		ON c.id=i.conversation_id AND c.account_id=i.account_id WHERE i.id=? AND i.conversation_id=?`, ref.ItemID, ref.ConversationID).
		Scan(&account)
	if errors.Is(err, sql.ErrNoRows) {
		return source, nil
	}
	if err != nil {
		return source, err
	}
	binding, phase, err := readAnalyzerOwner(ctx, q, account)
	if errors.Is(err, sql.ErrNoRows) {
		return source, nil
	}
	if err != nil {
		return source, err
	}
	if profile != GlobalProfile || phase != "active" || binding.OwnerPin != binding.LocalPin {
		return source, ErrAnalyzerOwnershipFence
	}
	var verified bool
	if err := q.QueryRowContext(ctx, `SELECT verified FROM most_analyzer_owner_scope WHERE account_id=?`, account).Scan(&verified); err != nil {
		return source, err
	}
	if !verified {
		return source, ErrAnalyzerOwnershipFence
	}
	var native, kind, summary, payload string
	err = q.QueryRowContext(ctx, `SELECT p.source_key,i.native_id,i.kind,i.summary,i.payload FROM most_analyzer_owner_source p
		JOIN most_item i ON i.id=p.item_id AND i.account_id=? AND i.conversation_id=?
		JOIN most_analyzer_owner_scope o ON o.scope_id=p.scope_id AND i.ts>=o.cutover_ts
		JOIN most_analyzer_ref r ON r.item_id=p.item_id AND r.fingerprint=p.fingerprint AND r.profile_id=?
		WHERE p.item_id=? AND p.scope_id=? AND p.fingerprint=? AND i.from_me=0 AND i.relation_type=''
		AND NOT EXISTS (SELECT 1 FROM most_item d WHERE d.relates_to=i.native_id AND d.relates_to<>'' AND d.relation_type='redaction' AND d.send_status<>'failed')`,
		account, ref.ConversationID, profile, ref.ItemID, binding.ScopeID, ref.Fingerprint).Scan(&source.Key, &native, &kind, &summary, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return analyzerOwnedSource{}, errAnalyzerOwnerSourceChanged
	}
	if err != nil {
		return analyzerOwnedSource{}, err
	}
	if AnalyzerItemFingerprint(account, native, kind, summary, payload) != ref.Fingerprint {
		return analyzerOwnedSource{}, errAnalyzerOwnerSourceChanged
	}
	source.AnalyzerOwnerBinding, source.ItemID = binding, ref.ItemID
	return source, nil
}

func AnalyzerItemFingerprint(account, native, kind, summary, payload string) string {
	h := sha256.New()
	for _, part := range []string{account, native, kind, summary, payload} {
		_, _ = h.Write(binary.AppendUvarint(nil, uint64(len(part))))
		_, _ = h.Write([]byte(part))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// RememberAnalyzerOwnerSource accepts only a connector-verified canonical native event. Its
// account remains local, and the receipt uses the exact event independent of database row IDs.
func (s *Store) RememberAnalyzerOwnerSource(ctx context.Context, account, canonical string, ref AnalyzerRef) error {
	if len(canonical) > 256 || canonical == "" || ref.Fingerprint == "" {
		return ErrAnalyzerOwnershipScope
	}
	binding, _, err := readAnalyzerOwner(ctx, s.queryer(), account)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	key, err := hex.DecodeString(binding.ScopeID)
	if err != nil {
		return err
	}
	encoded, _ := json.Marshal([]string{"analyzer-source-v1", canonical})
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(encoded)
	_, err = s.DB.ExecContext(ctx, `INSERT INTO most_analyzer_owner_source(item_id,scope_id,source_key,fingerprint)
		SELECT i.id,?,?,? FROM most_item i WHERE i.id=? AND i.account_id=? AND i.conversation_id=?
		ON CONFLICT(item_id) DO UPDATE SET fingerprint=excluded.fingerprint
		WHERE scope_id=excluded.scope_id AND source_key=excluded.source_key`,
		binding.ScopeID, hex.EncodeToString(mac.Sum(nil)), ref.Fingerprint, ref.ItemID, account, ref.ConversationID)
	return err
}
