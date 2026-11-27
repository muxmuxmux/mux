package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"most/core/people"
	"most/core/sources/gphotos"
	"most/core/store"
)

type contactDetailSource struct {
	Network    string `json:"network"`
	IdentityID int64  `json:"identity_id"`
	Label      string `json:"label,omitempty"`
	Value      string `json:"value"`
	DetailID   string `json:"detail_id,omitempty"`
}

type contactDetailRow struct {
	Kind    string                `json:"kind"`
	Value   string                `json:"value"`
	Sources []contactDetailSource `json:"sources"`
}

type contactPhoneCard struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	IdentityID int64  `json:"identity_id"`
}

type contactDetails struct {
	Rows        []contactDetailRow `json:"rows"`
	PhoneCards  []contactPhoneCard `json:"phone_cards"`
	CanAddLocal bool               `json:"can_add_local"`
}

var supportedContactDetails = []string{
	"phone", "email", "postal", "company", "title", "birthday", "nickname", "website", "note", "custom",
}

func contactDetailKey(v store.ContactDetailValue) string {
	if v.Normalized != "" && v.Kind == "phone" {
		return v.Kind + "\x00" + v.Normalized
	}
	var key string
	switch v.Kind {
	case "phone":
		key = people.NormalizePhone(v.Value, "")
	case "email":
		key = people.NormalizeEmail(v.Value)
	case "website":
		if u := contactWebsiteURL(v.Value); u != nil {
			key = u.String()
		}
	case "custom":
		key = cases.Fold().String(norm.NFC.String(strings.Join(strings.Fields(v.Label), " "))) + "\x00" + strings.TrimSpace(v.Value)
	}
	if key == "" {
		key = norm.NFC.String(strings.Join(strings.Fields(v.Value), " "))
		if v.Kind != "note" {
			key = cases.Fold().String(key)
		}
	}
	return v.Kind + "\x00" + key
}

func contactWebsiteURL(value string) *url.URL {
	if !strings.Contains(value, "://") {
		value = "https://" + value
	}
	u, err := url.Parse(value)
	if err != nil || u.User != nil || u.Hostname() == "" || u.Scheme != "https" && u.Scheme != "http" {
		return nil
	}
	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""
	if u.Path == "" {
		u.Path = "/"
	}
	return u
}

func (c *Core) contactDetailIdentities(ctx context.Context, personID int64, profileID string) ([]*people.IdentityInfo, error) {
	p, err := c.people.Person(ctx, personID)
	if err != nil {
		return nil, err
	}
	if p == nil || profileID == "" {
		return nil, errors.New("this contact is unavailable in the active profile")
	}
	if profileID != store.EverythingProfile && profileID != store.GlobalProfile {
		if profile, err := c.Store.GetProfile(ctx, profileID); err != nil || profile == nil {
			return nil, errors.New("the selected profile is no longer available")
		}
	}
	allowed, all, err := c.Store.ProfileAccounts(ctx, profileID)
	if err != nil {
		return nil, err
	}
	identities := slices.DeleteFunc(slices.Clone(p.Identities), func(id *people.IdentityInfo) bool {
		return !all && !identityAddressInAccounts(id, allowed) && !(id.Network == gphotos.Network && allowed[gphotos.AccountID])
	})
	if len(identities) == 0 {
		return nil, errors.New("this contact is unavailable in the active profile")
	}
	return identities, nil
}

func (c *Core) contactDetails(ctx context.Context, personID int64, identities []*people.IdentityInfo) (*contactDetails, error) {
	out := &contactDetails{Rows: []contactDetailRow{}, PhoneCards: []contactPhoneCard{}, CanAddLocal: len(identities) > 0}
	positions, visible := map[string]int{}, map[int64]bool{}
	add := func(v store.ContactDetailValue, src contactDetailSource) {
		if !slices.Contains(supportedContactDetails, v.Kind) || v.Value == "" {
			return
		}
		src.Label, src.Value = v.Label, v.Value
		key := contactDetailKey(v)
		i, exists := positions[key]
		if !exists {
			i = len(out.Rows)
			positions[key] = i
			out.Rows = append(out.Rows, contactDetailRow{Kind: v.Kind, Value: v.Value})
		}
		if !slices.Contains(out.Rows[i].Sources, src) {
			out.Rows[i].Sources = append(out.Rows[i].Sources, src)
		}
	}
	for _, ident := range identities {
		visible[ident.ID] = true
		src := contactDetailSource{Network: ident.Network, IdentityID: ident.ID}
		var typedPhones, typedEmails bool
		if ident.Network == "androidcontacts" || ident.Network == "maccontacts" {
			var values []store.ContactDetailValue
			if err := c.Store.IdentityExtraField(ctx, ident.ID, store.DeviceContactDetailsField, &values); err != nil {
				return nil, err
			}
			for _, value := range values {
				add(value, src)
				typedPhones = typedPhones || value.Kind == "phone"
				typedEmails = typedEmails || value.Kind == "email"
			}
			if ident.Network == "androidcontacts" && strings.HasPrefix(ident.NativeID, "device/") {
				out.PhoneCards = append(out.PhoneCards, contactPhoneCard{Key: strings.TrimPrefix(ident.NativeID, "device/"),
					Name: ident.DisplayName, IdentityID: ident.ID})
			}
		}
		if !typedPhones {
			for _, phone := range ident.Phones {
				add(store.ContactDetailValue{Kind: "phone", Value: phone}, src)
			}
		}
		if !typedEmails {
			for _, email := range ident.Emails {
				add(store.ContactDetailValue{Kind: "email", Value: email}, src)
			}
		}
	}
	local, err := c.Store.LocalContactDetails(ctx, personID)
	if err != nil {
		return nil, err
	}
	for _, detail := range local {
		if visible[detail.IdentityID] {
			add(detail.ContactDetailValue, contactDetailSource{Network: "most", IdentityID: detail.IdentityID, DetailID: detail.ID})
		}
	}
	slices.SortStableFunc(out.Rows, func(a, b contactDetailRow) int {
		return slices.Index(supportedContactDetails, a.Kind) - slices.Index(supportedContactDetails, b.Kind)
	})
	return out, nil
}

type contactDetailParams struct {
	PersonID   int64  `json:"person_id"`
	ProfileID  string `json:"profile_id"`
	DetailID   string `json:"detail_id"`
	IdentityID int64  `json:"identity_id"`
	store.ContactDetailValue
}

func (c *Core) handleContactDetails(method string, params json.RawMessage) (any, error) {
	p, err := parse[contactDetailParams](params)
	if err != nil {
		return nil, err
	}
	if method == "person.detail_website_icon" {
		return nil, c.setContactWebsiteIcon(c.ctx, p)
	}
	identities, err := c.contactDetailIdentities(c.ctx, p.PersonID, p.ProfileID)
	if err != nil {
		return nil, err
	}
	if method == "person.details" {
		return c.contactDetails(c.ctx, p.PersonID, identities)
	}
	fresh := p.DetailID == "" && method == "person.detail_save"
	if fresh {
		p.DetailID = uuid.NewString()
		// Prefer a linked provider identity that remains when device contacts permission is revoked.
		p.IdentityID = identities[0].ID
		for _, identity := range identities {
			if identity.Network != "androidcontacts" && identity.Network != "maccontacts" {
				p.IdentityID = identity.ID
				break
			}
		}
	}
	if _, err := uuid.Parse(p.DetailID); err != nil || !slices.ContainsFunc(identities, func(i *people.IdentityInfo) bool { return i.ID == p.IdentityID }) {
		return nil, errors.New("this detail or contact is no longer available")
	}
	var value *store.ContactDetailValue
	if method == "person.detail_save" {
		p.Value, p.Label, p.Normalized = strings.TrimSpace(p.Value), strings.TrimSpace(p.Label), ""
		if !slices.Contains(supportedContactDetails, p.Kind) || p.Value == "" || len(p.Value) > 4096 ||
			utf8.RuneCountInString(p.Label) > 100 || p.Kind == "custom" && p.Label == "" {
			return nil, errors.New("enter a supported type, value, and label for a custom detail")
		}
		if p.Kind == "website" && contactWebsiteURL(p.Value) == nil {
			return nil, errors.New("enter a website address")
		}
		value = &p.ContactDetailValue
	}
	if err := c.Store.SetLocalContactDetail(c.ctx, p.PersonID, p.IdentityID, p.DetailID, value, fresh); err != nil {
		return nil, err
	}
	c.publish(map[string]any{"type": "contact.details_changed", "person_id": p.PersonID})
	return c.contactDetails(c.ctx, p.PersonID, identities)
}
