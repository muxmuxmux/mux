package store

import (
	"context"
	"encoding/json"
)

// PresenceIdentity is one identity a received presence snapshot reports as online.
type PresenceIdentity struct {
	AccountID string
	NativeID  string
}

// DiscordOnline lists the Discord friends whose current gateway snapshot says online. Idle, do
// not disturb, invisible and offline are not online (chat-networks.md "Contact presence").
func (s *Store) DiscordOnline(ctx context.Context, nowMS int64) ([]PresenceIdentity, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT b.account_id, i.native_id, b.body FROM most_profile_about b
		JOIN most_identity i ON i.id = b.identity_id
		JOIN most_account a ON a.id = b.account_id AND a.network = i.network
		WHERE i.network = 'discord' AND b.body <> '' AND b.updated_ts <= ?
		ORDER BY b.account_id, i.native_id`, nowMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PresenceIdentity
	for rows.Next() {
		var row PresenceIdentity
		var body string
		if err := rows.Scan(&row.AccountID, &row.NativeID, &body); err != nil {
			return nil, err
		}
		if DiscordPresenceOnline(body) {
			out = append(out, row)
		}
	}
	return out, rows.Err()
}

// DiscordPresenceOnline reports whether a Discord snapshot's presence is exactly online.
func DiscordPresenceOnline(body string) bool {
	var snapshot struct{ Presence string }
	return json.Unmarshal([]byte(body), &snapshot) == nil && snapshot.Presence == "Online"
}

// PresencePerson is the person behind an online identity.
type PresencePerson struct {
	ID     int64
	Name   string
	Avatar string
}

// PeopleForIdentities resolves known identities of a network to their people, skipping the
// user's own person. The account must belong to that network.
func (s *Store) PeopleForIdentities(ctx context.Context, network, accountID string, nativeIDs []string) ([]PresencePerson, error) {
	if len(nativeIDs) == 0 {
		return nil, nil
	}
	args := []any{network, accountID}
	for _, id := range nativeIDs {
		args = append(args, id)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT p.id, p.display_name, p.avatar FROM most_identity i
		JOIN most_person_identity pi ON pi.identity_id = i.id
		JOIN most_person p ON p.id = pi.person_id
		WHERE i.network = ? AND p.is_self = 0
			AND EXISTS (SELECT 1 FROM most_account a WHERE a.id = ? AND a.network = i.network)
			AND i.native_id IN (`+placeholders(len(nativeIDs))+`)
		ORDER BY p.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PresencePerson
	for rows.Next() {
		var p PresencePerson
		if err := rows.Scan(&p.ID, &p.Name, &p.Avatar); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
