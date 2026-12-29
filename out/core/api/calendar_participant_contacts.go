package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"most/core/localmx"
	"most/core/people"
	"most/core/sources/devicecontacts"
	"most/core/store"
)

func (c *Core) calendarParticipantContacts(ctx context.Context, raw json.RawMessage) (map[string]store.AvatarMember, error) {
	p, err := parse[struct {
		ProfileID      string   `json:"profile_id"`
		Emails         []string `json:"emails"`
		RefreshAvatars bool     `json:"refresh_avatars"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if len(p.Emails) > 100 {
		return nil, errors.New("too many participant addresses")
	}
	if err := c.checkCalendarReadProfile(ctx, p.ProfileID); err != nil {
		return nil, err
	}
	emails := make([]string, 0, len(p.Emails))
	for _, raw := range p.Emails {
		if email := calendarAudienceEmail(raw); email != "" {
			emails = append(emails, strings.ToLower(email))
		}
	}
	contacts, err := c.reads.CalendarParticipantContacts(ctx, p.ProfileID, emails)
	if err != nil {
		return nil, err
	}
	if err = c.checkCalendarReadProfile(ctx, p.ProfileID); err != nil {
		return nil, err
	}
	if p.RefreshAvatars && !c.receiptPolicy().Incognito {
		queued := make(map[int64]bool)
		for _, email := range emails {
			contact, found := contacts[email]
			if found && !c.blobs.HasLocalAvatar(contact.Avatar) && !queued[contact.PersonID] {
				queued[contact.PersonID] = true
				c.queueVisibleAvatar(avatarDemand{PersonID: contact.PersonID, ProfileID: p.ProfileID, calendarProfileOnly: true})
			}
		}
	}
	return contacts, nil
}

func (c *Core) calendarParticipantDeviceContact(ctx context.Context, raw json.RawMessage) (bool, error) {
	p, err := parse[struct {
		ProfileID    string `json:"profile_id"`
		Network      string `json:"network"`
		Email        string `json:"email"`
		ContactEmail string `json:"contact_email"`
		Key          string `json:"key"`
		Name         string `json:"name"`
		Photo        []byte `json:"photo"`
		store.CalendarOccurrenceRef
	}](raw)
	if err != nil {
		return false, err
	}
	if p.Network != "androidcontacts" || c.cfg.MacHost {
		return false, nil
	}
	email := people.NormalizeEmail(p.Email)
	if email == "" || email != people.NormalizeEmail(p.ContactEmail) || people.IsGitHubSystemAddress(email) ||
		len(email) > 320 || strings.TrimSpace(p.Key) == "" || len(p.Key) > 512 || len(p.Name) > 1024 || len(p.Photo) > 128_000 {
		return false, nil
	}
	active := func() bool { return c.appVisible() && !c.receiptPolicy().Incognito }
	if !active() {
		return false, nil
	}
	card := store.CalendarDeviceContact{
		Profile: p.ProfileID, NativeID: devicecontacts.NativeID(p.Key), Name: strings.TrimSpace(p.Name),
		Email: email, Occurrence: p.CalendarOccurrenceRef, At: c.now().UnixMilli(),
	}
	if len(p.Photo) != 0 && c.blobs != nil {
		card.Avatar = string(c.blobs.URI(localmx.BlobContentHash(p.Photo)))
	}
	match := people.MatchEmail(email)
	id, err := c.Store.SeedCalendarDeviceContact(ctx, card, func(address string) bool {
		return people.MatchEmail(address) == match
	}, active)
	if err != nil || id == 0 {
		return false, err
	}
	// Publish a thumbnail only after the transaction has accepted and referenced it.
	if card.Avatar != "" {
		if _, err := c.blobs.Put(p.Photo); err != nil {
			return true, errors.Join(err, c.Store.RestoreIdentityAvatar(ctx, id, card.Avatar, ""))
		}
	}
	return true, nil
}
