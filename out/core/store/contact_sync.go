package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"most/core/contactsync"
)

const contactSyncStateKey = "contact_sync.v1:"
const orderedContactSyncStateKey = "contact_sync.v2:"
const ContactSyncClockKey = "contact_sync.observed_clock"

func contactSyncPrefix(version int) string {
	if version == contactsync.OrderedVersion {
		return orderedContactSyncStateKey
	}
	return contactSyncStateKey
}

type contactSyncState struct {
	Device     string                `json:"device"`
	Enabled    bool                  `json:"enabled"`
	Outgoing   string                `json:"outgoing"`
	Generation string                `json:"generation,omitempty"`
	Revision   int64                 `json:"revision,omitempty"`
	Received   *contactsync.Snapshot `json:"received,omitempty"`
}

// ContactSyncPeer is a combined device pair and its saved decisions.
type ContactSyncPeer struct {
	ID       string
	Device   string
	Received *contactsync.Snapshot
}

func contactSyncPin(pin string) bool {
	decoded, err := hex.DecodeString(pin)
	return err == nil && len(decoded) == 32 && hex.EncodeToString(decoded) == pin
}

func readContactSyncState(raw string) (contactSyncState, error) {
	var state contactSyncState
	if len(raw) > contactsync.MaxBytes+1024 || json.Unmarshal([]byte(raw), &state) != nil || !contactSyncPin(state.Device) {
		return state, contactsync.ErrInvalid
	}
	if state.Received != nil {
		if _, err := state.Received.Encode(); err != nil {
			return state, err
		}
	}
	return state, nil
}

// EnableContactSync initializes storage for a verified combined pair. Earlier streams keep their generation.
func (s *Store) EnableContactSync(ctx context.Context, device, peer string) error {
	if !contactSyncPin(device) || !contactSyncPin(peer) || peer == device {
		return contactsync.ErrInvalid
	}
	key := contactSyncStateKey + peer
	data, err := json.Marshal(contactSyncState{Device: device, Enabled: true})
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO most_meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE
		SET value=CASE WHEN json_extract(most_meta.value,'$.device')=json_extract(excluded.value,'$.device')
			THEN json_set(most_meta.value,'$.enabled',json('true')) ELSE excluded.value END
		WHERE json_extract(most_meta.value,'$.enabled')<>1 OR json_extract(most_meta.value,'$.device')<>json_extract(excluded.value,'$.device')`, key, string(data))
	return err
}

func (s *Store) RemoveContactSync(ctx context.Context, peer string) error {
	if !contactSyncPin(peer) {
		return contactsync.ErrInvalid
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM most_meta WHERE key IN (?,?)`, contactSyncStateKey+peer, orderedContactSyncStateKey+peer)
	return err
}

func (s *Store) ContactSyncEnabled(ctx context.Context, device, peer string) (bool, error) {
	if !contactSyncPin(device) || !contactSyncPin(peer) || peer == device {
		return false, contactsync.ErrInvalid
	}
	var active bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM most_meta WHERE key=?
		AND json_extract(value,'$.device')=? AND json_extract(value,'$.enabled')=1)`,
		contactSyncStateKey+peer, device).Scan(&active)
	return active, err
}

func (s *Store) ContactSyncPeers(ctx context.Context) ([]ContactSyncPeer, error) {
	legacy, err := s.contactSyncPeers(ctx, contactsync.Version)
	if err != nil {
		return nil, err
	}
	ordered, err := s.contactSyncPeers(ctx, contactsync.OrderedVersion)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]ContactSyncPeer, len(legacy)+len(ordered))
	for _, peer := range legacy {
		byID[peer.ID] = peer
	}
	for _, peer := range ordered {
		if peer.Received != nil {
			byID[peer.ID] = peer
		}
	}
	peers := make([]ContactSyncPeer, 0, len(byID))
	for _, peer := range byID {
		peers = append(peers, peer)
	}
	slices.SortFunc(peers, func(a, b ContactSyncPeer) int { return strings.Compare(a.ID, b.ID) })
	return peers, nil
}

func (s *Store) contactSyncPeers(ctx context.Context, version int) ([]ContactSyncPeer, error) {
	prefix := contactSyncPrefix(version)
	rows, err := s.DB.QueryContext(ctx, `SELECT key,value FROM most_meta WHERE key BETWEEN ? AND ?`, prefix, prefix+"g")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var peers []ContactSyncPeer
	for rows.Next() {
		var key, raw string
		if err := rows.Scan(&key, &raw); err != nil {
			return nil, err
		}
		id := strings.TrimPrefix(key, prefix)
		if !contactSyncPin(id) {
			continue
		}
		state, err := readContactSyncState(raw)
		if err != nil {
			return nil, err
		}
		if state.Enabled && (state.Received == nil || state.Received.Version == version) {
			peers = append(peers, ContactSyncPeer{ID: id, Device: state.Device, Received: state.Received})
		}
	}
	return peers, rows.Err()
}

func (s *Store) updateContactSync(ctx context.Context, device, peer string, version int,
	change func(*sql.Tx, *contactSyncState) (bool, error)) (bool, error) {
	if !contactSyncPin(device) || !contactSyncPin(peer) || peer == device {
		return false, contactsync.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	key := contactSyncPrefix(version) + peer
	var raw string
	state := contactSyncState{Device: device, Enabled: true}
	switch err = tx.QueryRowContext(ctx, `SELECT value FROM most_meta WHERE key=?`, key).Scan(&raw); {
	case err == nil:
		state, err = readContactSyncState(raw)
		if err != nil {
			return false, err
		}
	case errors.Is(err, sql.ErrNoRows):
		if version != contactsync.OrderedVersion {
			return false, contactsync.ErrDisabled
		}
	default:
		return false, err
	}
	if state.Device != device {
		return false, contactsync.ErrDisabled
	}
	changed, err := change(tx, &state)
	if err != nil || !changed {
		return false, err
	}
	data, err := json.Marshal(state)
	if err != nil {
		return false, err
	}
	if err = setMeta(ctx, tx, key, string(data)); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// ExportContactSync advances only when the complete eligible source projection changes.
func (s *Store) ExportContactSync(ctx context.Context, device, peer string, decisions []contactsync.Decision) (contactsync.Snapshot, error) {
	return s.exportContactSync(ctx, device, peer, contactsync.Version, decisions)
}

func (s *Store) ExportOrderedContactSync(ctx context.Context, device, peer string, decisions []contactsync.Decision) (contactsync.Snapshot, error) {
	return s.exportContactSync(ctx, device, peer, contactsync.OrderedVersion, decisions)
}

func (s *Store) exportContactSync(ctx context.Context, device, peer string, version int, decisions []contactsync.Decision) (contactsync.Snapshot, error) {
	var result contactsync.Snapshot
	_, err := s.updateContactSync(ctx, device, peer, version, func(_ *sql.Tx, state *contactSyncState) (bool, error) {
		if !state.Enabled {
			return false, contactsync.ErrDisabled
		}
		if state.Generation == "" {
			var generation [16]byte
			if _, err := rand.Read(generation[:]); err != nil {
				return false, err
			}
			state.Generation = hex.EncodeToString(generation[:])
		}
		result = contactsync.Snapshot{Version: version, Generation: state.Generation, Revision: 1, Decisions: decisions}
		data, err := result.Encode()
		if err != nil {
			return false, err
		}
		digest := contactsync.Digest(data)
		if digest == state.Outgoing {
			result.Revision = state.Revision
			return false, nil
		}
		result.Revision = state.Revision + 1
		if _, err := result.Encode(); err != nil {
			return false, err
		}
		state.Outgoing, state.Revision = digest, result.Revision
		return true, nil
	})
	return result, err
}

// ApplyContactSync keeps the previous complete snapshot on decode, reset, or replay.
func (s *Store) ApplyContactSync(ctx context.Context, device, peer string, next contactsync.Snapshot) (bool, error) {
	data, err := next.Encode()
	if err != nil {
		return false, err
	}
	return s.updateContactSync(ctx, device, peer, next.Version, func(tx *sql.Tx, state *contactSyncState) (bool, error) {
		if !state.Enabled {
			return false, contactsync.ErrDisabled
		}
		if next.Version == contactsync.Version {
			var hasOrdered bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM most_meta WHERE key=?
				AND json_extract(value,'$.device')=? AND json_extract(value,'$.received.version')=?)`,
				orderedContactSyncStateKey+peer, device, contactsync.OrderedVersion).Scan(&hasOrdered); err != nil {
				return false, err
			}
			if hasOrdered {
				return false, contactsync.ErrOrderedRequired
			}
		}
		if previous := state.Received; previous != nil {
			if previous.Generation != next.Generation {
				return false, contactsync.ErrReset
			}
			if next.Revision == previous.Revision {
				stored, err := previous.Encode()
				if err != nil || !slices.Equal(data, stored) {
					return false, contactsync.ErrInvalid
				}
			}
			if next.Revision <= previous.Revision {
				return false, nil
			}
		}
		if next.Version == contactsync.OrderedVersion && len(next.Decisions) > 0 {
			clock := next.Decisions[len(next.Decisions)-1].Clock
			if _, err := tx.ExecContext(ctx, `INSERT INTO most_meta(key,value) VALUES(?,?)
				ON CONFLICT(key) DO UPDATE SET value=excluded.value
				WHERE CAST(excluded.value AS INTEGER)>CAST(most_meta.value AS INTEGER)`, ContactSyncClockKey, clock); err != nil {
				return false, err
			}
		}
		state.Received = &next
		return true, nil
	})
}

type ContactSyncIdentity struct {
	Network  string
	NativeID string
}

// ContactSyncIdentities provides only independently sourced Global direct-chat identities.
// The account, mark, profile and conversation checks share one read transaction.
func (s *Store) ContactSyncIdentities(ctx context.Context) ([]ContactSyncIdentity, error) {
	view, closeView, err := s.readSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	defer closeView()
	profiles, err := view.LoadMembership(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := view.queryer().QueryContext(ctx, `
		SELECT i.network,i.native_id,c.id,c.account_id,c.thread_kind,c.thread_person_id,c.thread_group_id,
			c.archived OR EXISTS(SELECT 1 FROM most_request_chat WHERE conversation_id=c.id)
		FROM most_identity i
		JOIN most_identity_source source ON source.identity_id=i.id AND source.origin='chat'
		JOIN most_account a ON a.id=source.account_id AND a.network=i.network AND a.kind='chat'
		JOIN most_conversation_identity ci ON ci.identity_id=i.id
		JOIN most_conversation c ON c.id=ci.conversation_id AND c.account_id=a.id AND c.kind='dm'
		WHERE i.network IN ('telegram','discord') AND COALESCE(a.bridge_id,'')=i.network AND COALESCE(a.login_id,'')<>''
			AND NOT EXISTS(SELECT 1 FROM most_account own WHERE own.network=i.network AND own.login_id=i.native_id)
			AND NOT EXISTS(SELECT 1 FROM most_person p WHERE p.id=c.thread_person_id AND p.is_self=1)
			AND NOT EXISTS (
				SELECT 1 FROM most_identity alias
				WHERE (alias.id=i.id OR alias.id IN (
					SELECT linked.identity_id FROM most_person_identity local
					JOIN most_person_identity linked ON linked.person_id=local.person_id WHERE local.identity_id=i.id
				)) AND (
					EXISTS(SELECT 1 FROM most_person_mark m WHERE m.network=alias.network AND m.native_id=alias.native_id
						AND m.mark IN ('hidden','blocked'))
					OR EXISTS(SELECT 1 FROM most_forgotten_identity f WHERE f.network=alias.network AND f.native_id=alias.native_id)
					OR EXISTS(SELECT 1 FROM most_self_identity self WHERE self.network=alias.network AND self.native_id=alias.native_id AND self.state='mine')
				)
			)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	eligible := map[ContactSyncIdentity]bool{}
	for rows.Next() {
		var identity ContactSyncIdentity
		var conv Conversation
		var restricted bool
		if err := rows.Scan(&identity.Network, &identity.NativeID, &conv.ID, &conv.AccountID, &conv.ThreadKind,
			&conv.ThreadPersonID, &conv.ThreadGroupID, &restricted); err != nil {
			return nil, err
		}
		conv.Network = identity.Network
		conv.Kind = "dm"
		thread := ThreadIDOf(&conv)
		if restricted || len(profiles.Claims(&conv, true)) != 0 || profiles.Assigned(thread) != "" || len(profiles.excluded[thread]) != 0 {
			eligible[identity] = false
		} else if _, seen := eligible[identity]; !seen {
			eligible[identity] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var identities []ContactSyncIdentity
	for id, ok := range eligible {
		if ok {
			identities = append(identities, id)
		}
	}
	return identities, nil
}
