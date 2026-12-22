package store

import (
	"context"
	"database/sql"
	"sort"
	"strings"
)

const archiveContactPinsSchema = `
CREATE TABLE most_archive_contact_pin (
	archive_id TEXT NOT NULL REFERENCES most_current_archive(id) ON DELETE CASCADE,
	thread_key TEXT NOT NULL,
	pinned INTEGER NOT NULL CHECK (pinned IN (0,1)),
	position INTEGER NOT NULL,
	updated_ts INTEGER NOT NULL,
	PRIMARY KEY (archive_id,thread_key)
) WITHOUT ROWID;
CREATE INDEX most_archive_contact_pin_key ON most_archive_contact_pin(thread_key);
CREATE TABLE most_archive_contact_pin_choice (
	profile_id TEXT NOT NULL,
	archive_scope TEXT NOT NULL,
	thread_key TEXT NOT NULL,
	pinned INTEGER NOT NULL CHECK (pinned IN (0,1)),
	position INTEGER NOT NULL,
	updated_ts INTEGER NOT NULL,
	PRIMARY KEY (profile_id,archive_scope,thread_key)
) WITHOUT ROWID;
`

const PortableContactNetworks = ",whatsapp,telegram,messenger,signal,instagram,discord,matrix,steam,reddit,xmpp,imessage,email,phone,"

// PortableLiveContactIdentity identifies connector namespaces whose native
// identity keys can be compared across installations.
func PortableLiveContactIdentity(network string) bool {
	return network != "" && !strings.Contains(network, ",") && strings.Contains(PortableContactNetworks, ","+network+",")
}

func ValidArchivePersonPin(p Pin) bool {
	anchor, prefixed := strings.CutPrefix(p.Key, "person:")
	network, native, split := strings.Cut(anchor, "/")
	return prefixed && split && len(network) > 0 && len(network) <= 64 &&
		network != "mux_archive" && len(native) > 0 && len(native) <= 4096 &&
		p.Position >= 0 && int64(p.Position) <= 1<<31-1 && p.UpdatedTS >= 0 && p.UpdatedTS <= 253402300799999
}

func applyArchiveContactPins(ctx context.Context, tx *sql.Tx, archive CurrentArchiveImport, receipt *CurrentArchiveReceipt) error {
	if archive.ContactPins == nil {
		return nil
	}
	for pin, err := range archive.ContactPins {
		if err != nil {
			return err
		}
		if !ValidArchivePersonPin(pin) {
			return ErrCurrentArchive
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO most_archive_contact_pin(archive_id,thread_key,pinned,position,updated_ts)
			VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`, archive.ID, pin.Key, pin.Pinned, pin.Position, pin.UpdatedTS)
		if err != nil {
			return err
		}
		added, err := result.RowsAffected()
		if err != nil {
			return err
		}
		receipt.ContactPinsAdded += added
	}
	return nil
}

func pinProfile(profile string) string {
	if profile == "" || profile == EverythingProfile {
		return GlobalProfile
	}
	return profile
}

type archivedPin struct {
	Pin
	threadID string
	scope    string
	local    bool
}

// Resolve the anchor against live connectors first, then against the source
// projection. The latter is confined to the original archive and its owner.
func (s *Store) archivePins(ctx context.Context, profile string) ([]archivedPin, error) {
	rows, err := s.queryer().QueryContext(ctx, `
		WITH scoped AS (
			SELECT p.*,CASE WHEN instr(?,','||substr(p.thread_key,8,instr(substr(p.thread_key,8),'/')-1)||',')>0
				THEN '' ELSE coalesce(o.origin,p.archive_id) END AS scope
			FROM most_archive_contact_pin p JOIN most_current_archive a ON a.id=p.archive_id
			LEFT JOIN most_archive_origin o ON o.archive_id=p.archive_id
			WHERE a.profile_id=?
		), ranked AS (
			SELECT scoped.*,row_number() OVER (PARTITION BY scope,thread_key
				ORDER BY updated_ts DESC,pinned,archive_id) AS rank FROM scoped
		)
		SELECT r.thread_key,coalesce(c.pinned,r.pinned),coalesce(c.position,r.position),
			coalesce(c.updated_ts,r.updated_ts),c.thread_key IS NOT NULL,r.archive_id,r.scope
		FROM ranked r LEFT JOIN most_archive_contact_pin_choice c
			ON c.profile_id=? AND c.archive_scope=r.scope AND c.thread_key=r.thread_key
		WHERE r.rank=1 ORDER BY coalesce(c.position,r.position),r.thread_key,r.archive_id`,
		PortableContactNetworks, pinProfile(profile), pinProfile(profile))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type sourcePin struct {
		archivedPin
		source string
	}
	var sources []sourcePin
	for rows.Next() {
		var p sourcePin
		if err = rows.Scan(&p.Key, &p.Pinned, &p.Position, &p.UpdatedTS, &p.local, &p.source, &p.scope); err != nil {
			return nil, err
		}
		sources = append(sources, p)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	var out []archivedPin
	for _, p := range sources {
		network, native, _ := strings.Cut(strings.TrimPrefix(p.Key, "person:"), "/")
		if PortableLiveContactIdentity(network) {
			p.threadID, err = s.ResolvePinKey(ctx, p.Key)
			if err != nil {
				return nil, err
			}
		}
		if p.threadID == "" {
			var id sql.NullInt64
			err = s.queryer().QueryRowContext(ctx, `SELECT CASE WHEN count(DISTINCT m.person_id)=1 THEN min(m.person_id) END
				FROM most_current_archive_identity i
				JOIN most_archive_person m ON m.archive_contact_id=i.contact_id AND m.synthetic=1
				JOIN most_person p ON p.id=m.person_id
				WHERE i.archive_id=? AND i.network=? AND i.native_id=? AND m.profile_id=?
					AND NOT (`+ArchivePersonSupersededSQL+`)`,
				p.source, network, native, pinProfile(profile)).Scan(&id)
			if err != nil {
				return nil, err
			}
			if id.Valid {
				p.threadID = PersonThreadID(id.Int64)
			}
		}
		if p.threadID != "" {
			out = append(out, p.archivedPin)
		}
	}
	return out, nil
}

// PinnedThreadsForProfile combines the device's existing pins with transferred
// pins. A local row on any identity of the contact takes precedence.
func (s *Store) PinnedThreadsForProfile(ctx context.Context, profile string) (map[string]int, error) {
	result, err := s.PinnedThreads(ctx)
	if err != nil {
		return nil, err
	}
	imported, err := s.archivePins(ctx, profile)
	if err != nil || len(imported) == 0 {
		return result, err
	}
	local, err := s.ListPins(ctx)
	if err != nil {
		return nil, err
	}
	localThreads := make(map[string]bool, len(local))
	for _, pin := range local {
		tid, err := s.ResolvePinKey(ctx, pin.Key)
		if err != nil {
			return nil, err
		}
		localThreads[tid] = true
	}
	next := 0
	for _, pos := range result {
		next = max(next, pos+1)
	}
	unpins := map[string]int64{}
	for _, pin := range imported {
		if !pin.Pinned {
			ts := pin.UpdatedTS
			if pin.local {
				ts = 1<<63 - 1
			}
			unpins[pin.threadID] = max(unpins[pin.threadID], ts)
		}
	}
	for _, pin := range imported {
		unpin, hasUnpin := unpins[pin.threadID]
		if _, already := result[pin.threadID]; pin.Pinned && !already && !localThreads[pin.threadID] &&
			(pin.local || !hasUnpin || pin.UpdatedTS > unpin) {
			result[pin.threadID] = next
			next++
		}
	}
	return result, nil
}

// SetTransferredPin changes an imported contact pin in its destination
// profile. Its durable anchor continues to identify the same contact after a
// new archive is imported. Ordinary local pins still use their existing path.
func (s *Store) SetTransferredPin(ctx context.Context, profile, threadID string, pinned bool) (bool, error) {
	local, err := s.ThreadHasPinRow(ctx, threadID)
	if err != nil || local {
		return false, err
	}
	pins, err := s.archivePins(ctx, profile)
	if err != nil {
		return false, err
	}
	var choices []archivedPin
	for _, pin := range pins {
		if pin.threadID == threadID {
			choices = append(choices, pin)
		}
	}
	if len(choices) == 0 {
		return false, nil
	}
	return true, s.saveTransferredPinChoices(ctx, profile, choices, pinned)
}

func (s *Store) saveTransferredPinChoices(ctx context.Context, profile string, choices []archivedPin, pinned bool) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, pin := range choices {
		if _, err = tx.ExecContext(ctx, `INSERT INTO most_archive_contact_pin_choice VALUES (?,?,?,?,?,?)
			ON CONFLICT(profile_id,archive_scope,thread_key) DO UPDATE SET pinned=excluded.pinned,
				position=excluded.position,updated_ts=excluded.updated_ts`,
			pinProfile(profile), pin.scope, pin.Key, pinned, pin.Position, now()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) ReorderTransferredPins(ctx context.Context, profile string, threads []string) error {
	pins, err := s.archivePins(ctx, profile)
	if err != nil {
		return err
	}
	order := map[string]int{}
	for i, tid := range threads {
		order[tid] = i
	}
	rank := func(pin archivedPin) int {
		if at, ok := order[pin.threadID]; ok {
			return at
		}
		return len(threads)
	}
	sort.SliceStable(pins, func(i, j int) bool { return rank(pins[i]) < rank(pins[j]) })
	var choices []archivedPin
	for _, pin := range pins {
		if pin.Pinned {
			pin.Position = len(choices)
			choices = append(choices, pin)
		}
	}
	if len(choices) == 0 {
		return nil
	}
	return s.saveTransferredPinChoices(ctx, profile, choices, true)
}
