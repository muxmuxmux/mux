package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"most/core/pinsync"
)

const (
	localChatPinPrefix = "device_sync_pin.local:"
	peerChatPinPrefix  = "device_sync_pin.peer:"
)

// DeviceChatPinPolicy is supplied by Core, which owns paired trust and bridge room parsing.
type DeviceChatPinPolicy struct {
	ExactRoom  func(*Conversation, *Account) bool
	Authorized func(device, peer string) bool
}

func (s *Store) SetDeviceChatPinPolicy(policy *DeviceChatPinPolicy) {
	s.deviceChatPins.Store(policy)
}

func (s *Store) chatPinPolicy() *DeviceChatPinPolicy {
	if s.deviceChatPins == nil {
		return nil
	}
	return s.deviceChatPins.Load()
}

type localChatPin struct {
	Account string `json:"account"`
	Room    string `json:"room"`
	Pinned  bool   `json:"pinned"`
	Clock   int64  `json:"clock"`
}

type peerChatPins struct {
	Device     string            `json:"device"`
	Generation string            `json:"generation"`
	Revision   int64             `json:"revision"`
	Outgoing   string            `json:"outgoing"`
	Received   *pinsync.Snapshot `json:"received,omitempty"`
}

type chatPinRemote struct {
	device, peer string
	pins         map[string]pinsync.Pin
}

func chatPinGlobal(profile string) bool {
	return profile == "" || profile == GlobalProfile || profile == EverythingProfile
}

func (s *Store) eligibleChatPin(ctx context.Context, c *Conversation, a *Account, membership *Membership, policy *DeviceChatPinPolicy) (bool, error) {
	if c == nil || c.ArchiveReadOnly || c.Archived || c.Request || c.ThreadKind == "person" ||
		c.ThreadGroupID != nil || c.Kind != "group" && c.Kind != "dm" ||
		!canonicalDeviceSyncLogin(a) || a.State == "LOGGED_OUT" || c.AccountID != a.ID ||
		!policy.ExactRoom(c, a) || len(membership.Claims(c, true)) != 0 ||
		membership.Assigned(ThreadIDOf(c)) != "" || len(membership.excluded[ThreadIDOf(c)]) != 0 {
		return false, nil
	}
	private, err := s.ShowInIncognito(ctx, c)
	if err != nil || private {
		return false, err
	}
	blocked, err := s.followupSourceBlocked(ctx, c.ID, 0, true)
	if err != nil || blocked {
		return false, err
	}
	var restricted bool
	err = s.queryer().QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM most_conversation
		WHERE thread_group_id=? AND id<>?) OR EXISTS(SELECT 1 FROM most_archive
		WHERE thread_key=? AND archived=1 AND archived_ts>=?)`,
		c.ID, c.ID, "conv:"+c.NativeID, c.LastActivityTS).Scan(&restricted)
	return !restricted, err
}

func (s *Store) readPinMeta(ctx context.Context, prefix string) (map[string]string, error) {
	rows, err := s.queryer().QueryContext(ctx, `SELECT key,value FROM most_meta WHERE key>=? AND key<?`, prefix, prefix+"g")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		out[strings.TrimPrefix(key, prefix)] = value
	}
	return out, rows.Err()
}

func (s *Store) readChatPinIntents(ctx context.Context) (map[string]localChatPin, error) {
	rows, err := s.readPinMeta(ctx, localChatPinPrefix)
	if err != nil {
		return nil, err
	}
	out := make(map[string]localChatPin, len(rows))
	for key, raw := range rows {
		var pin localChatPin
		if json.Unmarshal([]byte(raw), &pin) == nil && pin.Room != "" && pin.Account != "" &&
			pin.Clock > 0 && pin.Clock <= pinsync.MaxClock && key == pinsync.Key("", "", pin.Account, pin.Room) {
			out[key] = pin
		}
	}
	return out, nil
}

func (s *Store) readRemoteChatPins(ctx context.Context, policy *DeviceChatPinPolicy) ([]chatPinRemote, error) {
	rows, err := s.readPinMeta(ctx, peerChatPinPrefix)
	if err != nil {
		return nil, err
	}
	var out []chatPinRemote
	for peer, raw := range rows {
		var state peerChatPins
		if len(raw) > pinsync.MaxBytes+1024 || json.Unmarshal([]byte(raw), &state) != nil ||
			state.Received == nil || !policy.Authorized(state.Device, peer) {
			continue
		}
		if _, err := state.Received.Encode(); err != nil {
			continue
		}
		remote := chatPinRemote{device: state.Device, peer: peer, pins: make(map[string]pinsync.Pin, len(state.Received.Pins))}
		for _, pin := range state.Received.Pins {
			remote.pins[pin.Key] = pin
		}
		if len(remote.pins) != 0 {
			out = append(out, remote)
		}
	}
	return out, nil
}

func chatPinWinner(conv *Conversation, local map[string]localChatPin, remote []chatPinRemote) pinsync.Pin {
	intent := local[pinsync.Key("", "", conv.AccountID, conv.NativeID)]
	winner := pinsync.Pin{Pinned: intent.Pinned, Clock: intent.Clock}
	for _, origin := range remote {
		pin, ok := origin.pins[pinsync.Key(origin.device, origin.peer, conv.AccountID, conv.NativeID)]
		if ok && pin.Wins(winner) {
			winner = pin
		}
	}
	return winner
}

// SetDeviceChatPin records a first-party action and its local display state in the same transaction.
func (s *Store) SetDeviceChatPin(ctx context.Context, profile, thread string, pinned bool) (bool, error) {
	policy := s.chatPinPolicy()
	kind, id, err := ParseThreadID(thread)
	if err != nil || kind != 'c' || policy == nil || !chatPinGlobal(profile) {
		return false, nil
	}
	remote, err := s.readRemoteChatPins(ctx, policy)
	if err != nil {
		return false, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	view := &Store{readTx: tx}
	conv, err := view.ConversationLite(ctx, id)
	if err != nil || conv == nil {
		return false, err
	}
	account, err := view.GetAccount(ctx, conv.AccountID)
	if err != nil {
		return false, err
	}
	membership, err := view.LoadMembership(ctx)
	if err != nil {
		return false, err
	}
	eligible, err := view.eligibleChatPin(ctx, conv, account, membership, policy)
	if !eligible || err != nil {
		return false, err
	}
	local, err := view.readChatPinIntents(ctx)
	if err != nil {
		return false, err
	}
	clock := max(now(), chatPinWinner(conv, local, remote).Clock+1)
	if clock > pinsync.MaxClock {
		return false, pinsync.ErrInvalid
	}
	state := localChatPin{Account: conv.AccountID, Room: conv.NativeID, Pinned: pinned, Clock: clock}
	raw, err := json.Marshal(state)
	if err != nil {
		return false, err
	}
	key := localChatPinPrefix + pinsync.Key("", "", state.Account, state.Room)
	if err = setMeta(ctx, tx, key, string(raw)); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO most_pin(thread_key,pinned,position,updated_ts)
		VALUES(?,?,(SELECT coalesce(max(position),-1)+1 FROM most_pin WHERE pinned),?)
		ON CONFLICT(thread_key) DO UPDATE SET pinned=excluded.pinned,updated_ts=excluded.updated_ts`,
		"conv:"+conv.NativeID, pinned, now()); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// overlayDeviceChatPins reads only local pin intents and authenticated peer projections.
func (s *Store) overlayDeviceChatPins(ctx context.Context, profile string, convs []*Conversation, pins map[string]int) error {
	policy := s.chatPinPolicy()
	if policy == nil || !chatPinGlobal(profile) {
		return nil
	}
	local, err := s.readChatPinIntents(ctx)
	if err != nil {
		return err
	}
	remote, err := s.readRemoteChatPins(ctx, policy)
	if err != nil || len(local)+len(remote) == 0 {
		return err
	}
	view, closeView, err := s.readSnapshot(ctx)
	if err != nil {
		return err
	}
	defer closeView()
	membership, err := view.LoadMembership(ctx)
	if err != nil {
		return err
	}
	accounts := map[string]*Account{}
	type extraPin struct {
		thread string
		clock  int64
	}
	var extra []extraPin
	for _, c := range convs {
		if c.ArchiveReadOnly || c.ThreadKind == "person" || c.Kind != "group" && c.Kind != "dm" {
			continue
		}
		winner := chatPinWinner(c, local, remote)
		if winner.Clock == 0 {
			continue
		}
		a, found := accounts[c.AccountID]
		if !found {
			a, err = view.GetAccount(ctx, c.AccountID)
			if err != nil {
				return err
			}
			accounts[c.AccountID] = a
		}
		current, err := view.ConversationLite(ctx, c.ID)
		if err != nil {
			return err
		}
		if current == nil || current.NativeID != c.NativeID || current.AccountID != c.AccountID || ThreadIDOf(current) != ThreadIDOf(c) {
			continue
		}
		ok, err := view.eligibleChatPin(ctx, current, a, membership, policy)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		thread := ThreadIDOf(c)
		if !winner.Pinned {
			delete(pins, thread)
		} else if _, already := pins[thread]; !already {
			extra = append(extra, extraPin{thread: thread, clock: winner.Clock})
		}
	}
	slices.SortFunc(extra, func(a, b extraPin) int {
		if a.clock != b.clock {
			if a.clock < b.clock {
				return -1
			}
			return 1
		}
		return strings.Compare(a.thread, b.thread)
	})
	next := 0
	for _, position := range pins {
		next = max(next, position+1)
	}
	for _, pin := range extra {
		pins[pin.thread] = next
		next++
	}
	return nil
}

func (s *Store) RemoveDeviceChatPins(ctx context.Context, peer string) error {
	if !pinsync.ValidHex(peer, 32) {
		return pinsync.ErrInvalid
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM most_meta WHERE key=?`, peerChatPinPrefix+peer)
	return err
}

func updatePeerChatPins(ctx context.Context, tx *sql.Tx, device, peer string,
	update func(*peerChatPins) (bool, error)) (bool, error) {
	if device == peer || !pinsync.ValidHex(device, 32) || !pinsync.ValidHex(peer, 32) {
		return false, pinsync.ErrInvalid
	}
	key := peerChatPinPrefix + peer
	var raw string
	var state peerChatPins
	err := tx.QueryRowContext(ctx, `SELECT value FROM most_meta WHERE key=?`, key).Scan(&raw)
	if err == nil {
		if len(raw) > pinsync.MaxBytes+1024 || json.Unmarshal([]byte(raw), &state) != nil {
			return false, pinsync.ErrInvalid
		}
		if state.Device != device {
			state = peerChatPins{}
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	state.Device = device
	changed, err := update(&state)
	if err != nil || !changed {
		return false, err
	}
	data, err := json.Marshal(state)
	if err != nil {
		return false, err
	}
	return true, setMeta(ctx, tx, key, string(data))
}

func (s *Store) ExportDeviceChatPins(ctx context.Context, device, peer string) (pinsync.Snapshot, error) {
	policy := s.chatPinPolicy()
	if policy == nil {
		return pinsync.Snapshot{}, pinsync.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return pinsync.Snapshot{}, err
	}
	defer tx.Rollback()
	view := &Store{readTx: tx}
	local, err := view.readChatPinIntents(ctx)
	if err != nil {
		return pinsync.Snapshot{}, err
	}
	pins := []pinsync.Pin{}
	if len(local) != 0 {
		membership, err := view.LoadMembership(ctx)
		if err != nil {
			return pinsync.Snapshot{}, err
		}
		for _, p := range local {
			convs, err := view.liteConversations(ctx, "c.account_id=? AND c.native_id=?", p.Account, p.Room)
			if err != nil {
				return pinsync.Snapshot{}, err
			}
			if len(convs) != 1 {
				continue
			}
			account, err := view.GetAccount(ctx, p.Account)
			if err != nil {
				return pinsync.Snapshot{}, err
			}
			ok, err := view.eligibleChatPin(ctx, convs[0], account, membership, policy)
			if err != nil {
				return pinsync.Snapshot{}, err
			}
			if ok {
				pins = append(pins, pinsync.Pin{Key: pinsync.Key(device, peer, p.Account, p.Room), Pinned: p.Pinned, Clock: p.Clock})
				if len(pins) > pinsync.MaxPins {
					return pinsync.Snapshot{}, pinsync.ErrInvalid
				}
			}
		}
	}
	slices.SortFunc(pins, func(a, b pinsync.Pin) int { return strings.Compare(a.Key, b.Key) })
	var result pinsync.Snapshot
	changed, err := updatePeerChatPins(ctx, tx, device, peer, func(state *peerChatPins) (bool, error) {
		if state.Generation == "" {
			var generation [16]byte
			if _, err := rand.Read(generation[:]); err != nil {
				return false, err
			}
			state.Generation = hex.EncodeToString(generation[:])
		}
		result = pinsync.Snapshot{Version: pinsync.Version, Generation: state.Generation, Revision: 1, Pins: pins}
		data, err := result.Encode()
		if err != nil {
			return false, err
		}
		digest := pinsync.Digest(data)
		if state.Outgoing == digest && state.Revision > 0 {
			result.Revision = state.Revision
			return false, nil
		}
		if state.Revision == 1<<63-1 {
			return false, pinsync.ErrInvalid
		}
		state.Outgoing, state.Revision = digest, state.Revision+1
		result.Revision = state.Revision
		return true, nil
	})
	if err != nil || !changed {
		return result, err
	}
	return result, tx.Commit()
}

func (s *Store) ApplyDeviceChatPins(ctx context.Context, device, peer string, next pinsync.Snapshot) (bool, error) {
	data, err := next.Encode()
	if err != nil {
		return false, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	changed, err := updatePeerChatPins(ctx, tx, device, peer, func(state *peerChatPins) (bool, error) {
		if current := state.Received; current != nil {
			if current.Generation != next.Generation {
				return false, pinsync.ErrReset
			}
			if current.Revision == next.Revision {
				stored, err := current.Encode()
				if err != nil || !bytes.Equal(stored, data) {
					return false, pinsync.ErrInvalid
				}
			}
			if current.Revision >= next.Revision {
				return false, nil
			}
		}
		state.Received = &next
		return true, nil
	})
	if err != nil || !changed {
		return changed, err
	}
	return true, tx.Commit()
}
