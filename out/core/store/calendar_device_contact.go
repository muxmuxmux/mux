package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// ActiveCalendarProfile follows the profile switcher's Global fallback for an obsolete selection.
func (s *Store) ActiveCalendarProfile(ctx context.Context) (string, error) {
	var active string
	err := s.queryer().QueryRowContext(ctx, `SELECT COALESCE((SELECT value FROM most_pref WHERE scope = '' AND key = 'profile.active'), '')`).Scan(&active)
	if err != nil {
		return "", err
	}
	switch active {
	case "":
		return GlobalProfile, nil
	case GlobalProfile, EverythingProfile:
		return active, nil
	}
	var exists bool
	err = s.queryer().QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM most_profile WHERE id = ?)`, active).Scan(&exists)
	if err == nil && !exists {
		active = GlobalProfile
	}
	return active, err
}

// CalendarDeviceContact is exact, minimal Android Contacts evidence for one saved event guest.
type CalendarDeviceContact struct {
	Profile, NativeID, Name, Email, Avatar string
	Occurrence                             CalendarOccurrenceRef
	At                                     int64
}

// SeedCalendarDeviceContact verifies the saved guest in the same writer transaction that adds
// a missing card. The authoritative device snapshot owns replacement and removal of cards.
func (s *Store) SeedCalendarDeviceContact(ctx context.Context, card CalendarDeviceContact, relatedAddress func(string) bool, active func() bool) (int64, error) {
	const network = "androidcontacts"
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	snapshot := &Store{readTx: tx}
	current, err := snapshot.ActiveCalendarProfile(ctx)
	if err != nil || current != card.Profile {
		return 0, err
	}
	item, err := snapshot.ScopedSurfacedCalendarItem(ctx, card.Profile, card.Occurrence, card.At)
	if err != nil || item == nil || !calendarOccurrenceHasGuest(item.Payload, card.Email) {
		return 0, err
	}
	var ready bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM most_account
		WHERE id = ? AND kind = 'contacts' AND network = ? AND state = 'CONNECTED'
		AND NOT EXISTS (SELECT 1 FROM most_identity WHERE network = ? AND native_id = ?)
		AND NOT EXISTS (SELECT 1 FROM most_forgotten_identity WHERE network = ? AND native_id = ?))`,
		network+":device", network, network, card.NativeID, network, card.NativeID).Scan(&ready)
	if err != nil || !ready {
		return 0, err
	}
	eligible, err := snapshot.calendarContactSeedEligible(ctx, card.Profile, card.Email, relatedAddress)
	if err != nil || !eligible || !active() {
		return 0, err
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO most_identity (network, native_id, display_name, avatar)
		VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING RETURNING id`, network, card.NativeID, card.Name, card.Avatar).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO most_identity_key (identity_id, type, value) VALUES (?, 'email', ?)`, id, card.Email); err != nil {
		return 0, err
	}
	if !active() {
		return 0, nil
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	s.identityChanged(id)
	return id, nil
}

func calendarOccurrenceHasGuest(payload []byte, email string) bool {
	var event struct {
		Organizer *calendarAvatarPerson  `json:"organizer"`
		Attendees []calendarAvatarPerson `json:"attendees"`
		Cancelled bool                   `json:"cancelled"`
	}
	if json.Unmarshal(payload, &event) != nil || event.Cancelled {
		return false
	}
	matches := func(guest calendarAvatarPerson) bool {
		return guest.Role != "resource" && strings.EqualFold(strings.TrimSpace(guest.Email), email)
	}
	if event.Organizer != nil && matches(*event.Organizer) {
		return true
	}
	for _, guest := range event.Attendees {
		if matches(guest) {
			return true
		}
	}
	return false
}

// Only an unclaimed exact Calendar email stub may already own the address. A miss from a scoped
// contact read could instead be an alias, hidden contact, or contact assigned to another profile.
func (s *Store) calendarContactSeedEligible(ctx context.Context, profile, email string, relatedAddress func(string) bool) (bool, error) {
	at := strings.LastIndexByte(email, '@')
	if at < 1 {
		return false, nil
	}
	domain := email[at:]
	aliasDomain := domain
	if domain == "@gmail.com" || domain == "@googlemail.com" {
		domain, aliasDomain = "@gmail.com", "@googlemail.com"
	}
	rows, err := s.queryer().QueryContext(ctx, `
		SELECT k.value, i.network, i.native_id, COALESCE(p.id, 0),
			COALESCE(p.is_self, 0) OR EXISTS (SELECT 1 FROM most_identity_source src WHERE src.identity_id = i.id)
			OR EXISTS (SELECT 1 FROM most_conversation_identity ci WHERE ci.identity_id = i.id)
			OR EXISTS (SELECT 1 FROM most_person_identity other WHERE other.person_id = p.id AND other.identity_id <> i.id)
			OR EXISTS (SELECT 1 FROM most_person_mark m WHERE m.network = i.network AND m.native_id = i.native_id AND m.mark IN ('hidden', 'blocked'))
			OR EXISTS (SELECT 1 FROM most_forgotten_identity f WHERE f.network = i.network AND f.native_id = i.native_id)
			OR EXISTS (SELECT 1 FROM most_archive_person ap WHERE ap.person_id = p.id AND ap.synthetic = 1)
		FROM most_identity_key k JOIN most_identity i ON i.id = k.identity_id
		LEFT JOIN most_person_identity link ON link.identity_id = i.id
		LEFT JOIN most_person p ON p.id = link.person_id
		WHERE k.type = 'email' AND (substr(k.value, -length(?)) = ? OR substr(k.value, -length(?)) = ?)`,
		domain, domain, aliasDomain, aliasDomain)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var stubPerson int64
	for rows.Next() {
		var value, network, native string
		var person int64
		var claimed bool
		if err := rows.Scan(&value, &network, &native, &person, &claimed); err != nil {
			return false, err
		}
		if !relatedAddress(value) {
			continue
		}
		if value != email || network != "email" || native != email || claimed {
			return false, nil
		}
		stubPerson = person
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	rows.Close()
	if stubPerson == 0 {
		return true, nil
	}
	membership, err := s.LoadMembership(ctx)
	if err != nil {
		return false, err
	}
	thread := PersonThreadID(stubPerson)
	assigned := membership.Assigned(thread)
	return assigned == "" && !membership.Excluded(thread, profile), nil
}
