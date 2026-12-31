package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

const (
	FinderAccountKind    = "finder"
	GoogleFindHubNetwork = "googlefindhub"
	AppleFindMyNetwork   = "applefindmy"
)

var ErrFinderDeviceMissing = errors.New("this device is unavailable on the selected Find account")

type FinderPosition struct {
	Lat        float64 `json:"lat"`
	Lng        float64 `json:"lng"`
	Current    bool    `json:"current,omitempty"`
	ObservedAt int64   `json:"observed_at,omitempty"`
	ReceivedAt int64   `json:"received_at,omitempty"`
}

type FinderStatus struct {
	Status     string `json:"status"`
	RecordedAt int64  `json:"recorded_at"`
	LastSeenAt int64  `json:"last_seen_at,omitempty"`
}

type FinderObservation struct {
	FinderStatus
	Source           string          `json:"source,omitempty"`
	Relationship     string          `json:"relationship,omitempty"`
	ModelName        string          `json:"model_name,omitempty"`
	DeviceType       string          `json:"device_type,omitempty"`
	Location         *FinderPosition `json:"location,omitempty"`
	LocationDisabled bool            `json:"location_disabled,omitempty"`
	History          []FinderStatus  `json:"history,omitempty"`
}

type FinderDevice struct {
	FinderObservation
	AccountID      string `json:"account_id"`
	Provider       string `json:"provider"`
	DeviceID       string `json:"device_id"`
	Name           string `json:"name"`
	Avatar         string `json:"avatar,omitempty"`
	IdentityID     int64  `json:"identity_id"`
	ConversationID int64  `json:"conversation_id"`
	PersonID       int64  `json:"person_id"`
	InMyProfile    bool   `json:"in_my_profile,omitempty"`
}

const finderDevicePrefix = "/device/"
const AppleFinderOwnedDevicesState = "provider.owned_devices"
const AppleFinderSelfSource = "apple_find_my_self"

func deleteFinderAccountIdentities(ctx context.Context, tx *sql.Tx, accountID string) error {
	var network string
	err := tx.QueryRowContext(ctx, `SELECT network FROM most_account WHERE id = ? AND kind = ?`,
		accountID, FinderAccountKind).Scan(&network)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM most_identity WHERE network = ?
		AND instr(native_id, ? || ?) = 1`, network, accountID, finderDevicePrefix); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM most_profile_member WHERE member_key = ?`, "acct:"+accountID)
	return err
}

// FinderDeviceNativeID binds both the conversation and identity to an exact account.
func FinderDeviceNativeID(accountID, deviceID string) string {
	return accountID + finderDevicePrefix + deviceID
}

func (s *Store) FinderDeviceRoute(ctx context.Context, accountID, deviceID string) (string, error) {
	return s.SourceState(ctx, accountID, FinderDeviceNativeID(accountID, deviceID)+"/route")
}

// SetFinderDeviceRoute writes the chosen route only while its observation is still present.
func (s *Store) SetFinderDeviceRoute(ctx context.Context, accountID, deviceID, route string) error {
	key := FinderDeviceNativeID(accountID, deviceID)
	result, err := s.DB.ExecContext(ctx, `INSERT INTO most_source_state (account_id, key, value)
		SELECT account_id, key || '/route', ? FROM most_source_state WHERE account_id = ? AND key = ?
		ON CONFLICT (account_id, key) DO UPDATE SET value = excluded.value`, route, accountID, key)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrFinderDeviceMissing
	}
	return err
}

// SaveFinderDevice commits the observation, identity and channel together. No synthetic message
// or identity key is created. An existing manual link supplies the channel's person.
func (s *Store) SaveFinderDevice(ctx context.Context, device FinderDevice, create bool) (*FinderDevice, error) {
	return s.saveFinderDevice(ctx, device, create, false)
}

// ObserveFinderDevice refreshes an exact device from its verified provider identity.
func (s *Store) ObserveFinderDevice(ctx context.Context, device FinderDevice) (*FinderDevice, error) {
	device.Source = "provider"
	return s.saveFinderDevice(ctx, device, false, true)
}

func (s *Store) saveFinderDevice(ctx context.Context, device FinderDevice, create, provider bool) (*FinderDevice, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var exists bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM most_account
		WHERE id = ? AND network = ? AND kind = ? AND COALESCE(bridge_id, '') = ''
		AND (COALESCE(login_id, '') <> '') = ?)`,
		device.AccountID, device.Provider, FinderAccountKind, provider).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrFinderDeviceMissing
	}
	native := FinderDeviceNativeID(device.AccountID, device.DeviceID)
	var previous string
	err = tx.QueryRowContext(ctx, `SELECT value FROM most_source_state WHERE account_id = ? AND key = ?`,
		device.AccountID, native).Scan(&previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if !provider && create != errors.Is(err, sql.ErrNoRows) {
		return nil, ErrFinderDeviceMissing
	}
	if previous != "" {
		var old FinderObservation
		if err = json.Unmarshal([]byte(previous), &old); err != nil {
			return nil, err
		}
		if (old.Source == "provider") != provider {
			return nil, ErrFinderDeviceMissing
		}
		device.History = old.History
		if old.Status != device.Status || !provider && old.LastSeenAt != device.LastSeenAt {
			device.History = append([]FinderStatus{old.FinderStatus}, device.History...)
		}
		if provider {
			device.keepFinderPosition(old)
			device.History = finderStatusChanges(device.Status, device.History)
		}
		device.History = device.History[:min(len(device.History), 20)]
	}
	if err = tx.QueryRowContext(ctx, `INSERT INTO most_identity (network, native_id, display_name)
		VALUES (?, ?, ?) ON CONFLICT (network, native_id) DO UPDATE SET display_name = excluded.display_name
		RETURNING id`, device.Provider, native, device.Name).Scan(&device.IdentityID); err != nil {
		return nil, err
	}
	err = tx.QueryRowContext(ctx, `SELECT person_id FROM most_person_identity WHERE identity_id = ?
		ORDER BY person_id LIMIT 1`, device.IdentityID).Scan(&device.PersonID)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `INSERT INTO most_person (display_name) VALUES (?) RETURNING id`,
			device.Name).Scan(&device.PersonID)
		if err == nil {
			_, err = tx.ExecContext(ctx, `INSERT INTO most_person_identity (person_id, identity_id, source)
				VALUES (?, ?, 'auto')`, device.PersonID, device.IdentityID)
		}
	}
	if err != nil {
		return nil, err
	}
	if err = tx.QueryRowContext(ctx, `INSERT INTO most_conversation
		(account_id, native_id, title, kind, thread_kind, thread_person_id, last_activity_ts)
		VALUES (?, ?, ?, 'dm', 'person', ?, ?) ON CONFLICT (native_id) DO UPDATE SET title = excluded.title,
			thread_person_id = excluded.thread_person_id
		WHERE most_conversation.account_id = excluded.account_id AND most_conversation.kind = 'dm'
		RETURNING id`, device.AccountID, native, device.Name, device.PersonID, device.RecordedAt).Scan(&device.ConversationID); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO most_conversation_identity (conversation_id, identity_id)
		VALUES (?, ?) ON CONFLICT DO NOTHING`, device.ConversationID, device.IdentityID); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO most_identity_source
		(identity_id, account_id, origin, first_seen, last_seen) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (identity_id, account_id, origin) DO UPDATE SET last_seen = excluded.last_seen`,
		device.IdentityID, device.AccountID, OriginChat, device.RecordedAt, device.RecordedAt); err != nil {
		return nil, err
	}
	row, err := json.Marshal(device.FinderObservation)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO most_source_state (account_id, key, value)
		VALUES (?, ?, ?) ON CONFLICT (account_id, key) DO UPDATE SET value = excluded.value`,
		device.AccountID, native, string(row)); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	s.identityChanged(device.IdentityID)
	s.conversationChanged(device.ConversationID)
	return &device, nil
}

// finderStatusChanges keeps the newest saved observation in each past run of the same status.
func finderStatusChanges(current string, rows []FinderStatus) []FinderStatus {
	changes := rows[:0]
	for _, row := range rows {
		if row.Status != current {
			changes = append(changes, row)
			current = row.Status
		}
	}
	return changes
}

// Before the position carried its own times, LastSeenAt came from the position itself.
func (o *FinderObservation) normalizeFinderPositionTimes() {
	if p := o.Location; o.Source == "provider" && p != nil && p.ReceivedAt == 0 {
		p.ObservedAt, p.ReceivedAt = o.LastSeenAt, o.RecordedAt
	}
}

func (o *FinderDevice) keepFinderPosition(previous FinderObservation) {
	if o.ModelName == "" {
		o.ModelName = previous.ModelName
	}
	if o.DeviceType == "" {
		o.DeviceType = previous.DeviceType
	}
	if o.LocationDisabled || previous.LocationDisabled && o.Location == nil {
		o.LocationDisabled = true
		o.Location = nil
		return
	}
	previous.normalizeFinderPositionTimes()
	old, point := previous.Location, o.Location
	if old == nil {
		return
	}
	if point == nil || point.ObservedAt < old.ObservedAt {
		kept := *old
		o.Location = &kept
		return
	}
	if point.ObservedAt == old.ObservedAt && point.Lat == old.Lat && point.Lng == old.Lng {
		point.ReceivedAt = old.ReceivedAt
		if o.Provider == AppleFindMyNetwork {
			// A sparse reread can omit Apple's earlier old or unfinished flag.
			point.Current = point.Current && old.Current
		}
	}
}

// FinderDevices reads the chosen account's existing devices and resolves each latest person
// through the exact device identity, including manual links and splits.
func (s *Store) FinderDevices(ctx context.Context, accountID string, conversationID, personID int64) ([]*FinderDevice, error) {
	query := `SELECT a.id, a.network, substr(c.native_id, length(a.id) + ?), c.title,
		i.id, c.id, pi.person_id, i.avatar, d.value, (pi.source = ? AND p.is_self = 1 AND a.state = 'CONNECTED')
		FROM most_account a
		JOIN most_conversation c ON c.account_id = a.id AND c.kind = 'dm'
		JOIN most_source_state d ON d.account_id = a.id AND d.key = c.native_id
		JOIN most_conversation_identity ci ON ci.conversation_id = c.id
		JOIN most_identity i ON i.id = ci.identity_id AND i.network = a.network AND i.native_id = c.native_id
		JOIN most_person_identity pi ON pi.identity_id = i.id
		JOIN most_person p ON p.id = pi.person_id
		WHERE a.id = ? AND a.kind = ? AND instr(c.native_id, a.id || ?) = 1`
	args := []any{len(finderDevicePrefix) + 1, AppleFinderSelfSource, accountID, FinderAccountKind, finderDevicePrefix}
	if conversationID != 0 {
		query += " AND c.id = ?"
		args = append(args, conversationID)
	}
	if personID != 0 {
		query += " AND pi.person_id = ?"
		args = append(args, personID)
	}
	rows, err := s.queryer().QueryContext(ctx, query+" ORDER BY c.title, c.id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*FinderDevice{}
	for rows.Next() {
		var d FinderDevice
		var raw string
		if err = rows.Scan(&d.AccountID, &d.Provider, &d.DeviceID, &d.Name, &d.IdentityID,
			&d.ConversationID, &d.PersonID, &d.Avatar, &raw, &d.InMyProfile); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &d.FinderObservation); err != nil {
			return nil, err
		}
		d.FinderObservation.normalizeFinderPositionTimes()
		d.InMyProfile = d.InMyProfile && d.Provider == AppleFindMyNetwork && d.Source == "provider" && d.Relationship == "owned"
		out = append(out, &d)
	}
	return out, rows.Err()
}
