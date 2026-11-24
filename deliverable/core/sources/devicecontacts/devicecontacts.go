// Package devicecontacts writes a device's own address book (Android ContactsContract, later the
// macOS Contacts framework) as contact cards (contacts.md "Phone contacts on Android"). The platform
// reads the address book and sends it whole; Sync makes the cards match that list exactly. Cards glue
// identities into persons by their phone and email keys (people.md); they never take part in a
// conversation.
package devicecontacts

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"most/core/people"
	"most/core/store"
)

// Contact is one address-book entry as the platform reads it.
type Contact struct {
	// Key is the platform's stable ID of the contact (Android's lookup key).
	Key    string   `json:"key"`
	Name   string   `json:"name"`
	Phones []string `json:"phones"`
	Emails []string `json:"emails"`
	// Photo is the contact's thumbnail (JPEG or PNG bytes); empty when it has none.
	Photo []byte `json:"photo,omitempty"`
}

// Blobs keeps photos content-addressed.
type Blobs interface {
	Put(data []byte) (string, error)
}

// Options configure one device address book.
type Options struct {
	// Network is the contacts network: "androidcontacts" or "maccontacts".
	Network string
	Store   *store.Store
	Blobs   Blobs
	// AvatarURI turns a blob hash into the avatar URI stored on the card.
	AvatarURI func(hash string) string
}

// AccountID is the account of a device address book, e.g. "androidcontacts:device".
func AccountID(network string) string { return network + ":device" }

// nativePrefix is the card native_id prefix: native_id is "device/<key>".
const nativePrefix = "device/"

// Result says what a sync changed.
type Result struct {
	Cards   int `json:"cards"`
	Changed int `json:"changed"`
	Removed int `json:"removed"`
}

// Sync writes contacts as cards and removes every card of this address book that is not among them.
// Phone numbers without a country code are read in region (the SIM's or locale's country).
func Sync(ctx context.Context, o Options, region string, contacts []Contact) (*Result, error) {
	st := o.Store
	acc := &store.Account{ID: AccountID(o.Network), Kind: "contacts", Network: o.Network, RemoteName: "Phone contacts"}
	if err := st.UpsertAccount(ctx, acc); err != nil {
		return nil, err
	}
	res := &Result{}
	keep := map[string]bool{}
	for i := range contacts {
		c := &contacts[i]
		if strings.TrimSpace(c.Key) == "" {
			continue
		}
		native := nativePrefix + c.Key
		if keep[native] {
			continue
		}
		keep[native] = true
		changed, err := apply(ctx, o, region, native, c)
		if err != nil {
			return res, err
		}
		res.Cards++
		if changed {
			res.Changed++
		}
	}
	cards, err := st.IdentitiesWithPrefix(ctx, o.Network, nativePrefix)
	if err != nil {
		return res, err
	}
	for _, card := range cards {
		if !keep[card.NativeID] {
			if err = st.DeleteIdentity(ctx, card.ID); err != nil {
				return res, err
			}
			res.Removed++
		}
	}
	// The account's health on the Accounts screen (contacts.md): synced, with how many.
	noun := "contacts"
	if res.Cards == 1 {
		noun = "contact"
	}
	_, err = st.SetAccountState(ctx, acc.ID, StateSynced, "", fmt.Sprintf("Synced %d %s", res.Cards, noun), "")
	return res, err
}

// Account states of a device address book, beyond the usual ones (contacts.md).
const (
	// StateSynced: the last sync succeeded.
	StateSynced = "CONNECTED"
	// StateAccessOff: the user turned contacts access off; nothing is read.
	StateAccessOff = "CONTACTS_OFF"
	// StateError: the last sync failed.
	StateError = "UNKNOWN_ERROR"
)

// SetState records a state the platform reports: access turned off, or a failed sync.
func SetState(ctx context.Context, st *store.Store, network, state, msg string) error {
	acc := &store.Account{ID: AccountID(network), Kind: "contacts", Network: network, RemoteName: "Phone contacts"}
	if err := st.UpsertAccount(ctx, acc); err != nil {
		return err
	}
	_, err := st.SetAccountState(ctx, acc.ID, state, "", msg, "")
	return err
}

// rawPhone is a number kept as written: trimmed, inner whitespace collapsed, or "" when it has no
// digit at all.
func rawPhone(p string) string {
	p = strings.Join(strings.Fields(p), " ")
	if !strings.ContainsFunc(p, unicode.IsDigit) {
		return ""
	}
	return p
}

// apply writes one contact and reports whether anything changed.
func apply(ctx context.Context, o Options, region, native string, c *Contact) (bool, error) {
	st := o.Store
	id, created, err := st.EnsureIdentity(ctx, o.Network, native, "")
	if err != nil {
		return false, err
	}
	cur, err := st.GetIdentity(ctx, id)
	if err != nil || cur == nil {
		return false, err
	}
	changed := created
	if name := strings.TrimSpace(c.Name); name != cur.DisplayName {
		if err = st.SetIdentityName(ctx, id, name); err != nil {
			return false, err
		}
		changed = true
	}
	want := map[[2]string]bool{}
	var raw []string
	for _, p := range c.Phones {
		if norm := people.NormalizePhone(p, region); norm != "" {
			want[[2]string{"phone", norm}] = true
		} else if p = rawPhone(p); p != "" && !slices.Contains(raw, p) {
			// Not E.164 in region (a foreign number saved without its country code, a short code):
			// kept as written for the profile, never a key (contacts.md).
			raw = append(raw, p)
		}
	}
	rawChanged, err := st.SetIdentityRawPhones(ctx, id, raw)
	if err != nil {
		return false, err
	}
	changed = changed || rawChanged
	for _, e := range c.Emails {
		if norm := people.NormalizeEmail(e); norm != "" {
			want[[2]string{"email", norm}] = true
		}
	}
	have, err := st.IdentityKeys(ctx, id)
	if err != nil {
		return false, err
	}
	for _, k := range have {
		if !want[k] {
			if err = st.RemoveIdentityKey(ctx, id, k[0], k[1]); err != nil {
				return false, err
			}
			changed = true
		}
		delete(want, k)
	}
	for k := range want {
		if err = st.AddIdentityKey(ctx, id, k[0], k[1]); err != nil {
			return false, err
		}
		changed = true
	}
	avatar := ""
	if len(c.Photo) > 0 && o.Blobs != nil && o.AvatarURI != nil {
		hash, err := o.Blobs.Put(c.Photo)
		if err != nil {
			return changed, err
		}
		avatar = o.AvatarURI(hash)
	}
	if avatar != cur.Avatar {
		if err = st.SetIdentityAvatar(ctx, id, avatar); err != nil {
			return false, err
		}
		changed = true
	}
	return changed, nil
}
