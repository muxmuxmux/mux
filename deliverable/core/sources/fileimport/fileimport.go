// Package fileimport reads the contact exports a user downloads from a network (directory.md "File
// imports"): LinkedIn's Connections.csv and Facebook's friends JSON. Each becomes contact cards on its
// own contacts network, through the same path as the phone's address book, so the cards glue
// identities by name and email like Google Contacts.
package fileimport

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"most/core/sources/devicecontacts"
	"most/core/store"
)

// Kinds of export and their contacts networks.
const (
	LinkedIn = "linkedin_csv"
	Facebook = "facebook_json"

	LinkedInNetwork = "linkedinexport"
	FacebookNetwork = "fbexport"
)

// NetworkOf returns the contacts network of an export kind.
func NetworkOf(kind string) (network, title string, err error) {
	switch kind {
	case LinkedIn:
		return LinkedInNetwork, "LinkedIn connections (file)", nil
	case Facebook:
		return FacebookNetwork, "Facebook friends (file)", nil
	}
	return "", "", fmt.Errorf("unknown export %q", kind)
}

// ParseLinkedIn reads Connections.csv: optional "Notes" lines, then a header with First Name,
// Last Name, URL, Email Address, Company, Position and Connected On.
func ParseLinkedIn(data []byte) ([]devicecontacts.Contact, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	start := -1
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "First Name,") {
			start = i
			break
		}
	}
	if start < 0 {
		return nil, errors.New("this isn't LinkedIn's Connections.csv: no First Name column")
	}
	r := csv.NewReader(strings.NewReader(strings.Join(lines[start:], "\n")))
	r.FieldsPerRecord = -1
	header, err := r.Read()
	if err != nil {
		return nil, err
	}
	col := map[string]int{}
	for i, h := range header {
		col[strings.TrimSpace(h)] = i
	}
	get := func(rec []string, name string) string {
		if i, ok := col[name]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}
	var out []devicecontacts.Contact
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		name := strings.TrimSpace(get(rec, "First Name") + " " + get(rec, "Last Name"))
		if name == "" {
			continue
		}
		key := strings.TrimSuffix(get(rec, "URL"), "/")
		if i := strings.LastIndex(key, "/in/"); i >= 0 {
			key = key[i+len("/in/"):]
		}
		if key == "" {
			key = "name/" + strings.ToLower(name)
		}
		c := devicecontacts.Contact{Key: key, Name: name}
		if email := get(rec, "Email Address"); strings.Contains(email, "@") {
			c.Emails = []string{email}
		}
		out = append(out, c)
	}
	return out, nil
}

// ParseFacebook reads the friends JSON of Facebook's "Download your information" (friends_v2 or
// the older friends list). Facebook writes UTF-8 bytes as \u00XX escapes, which are repaired.
func ParseFacebook(data []byte) ([]devicecontacts.Contact, error) {
	var doc struct {
		FriendsV2 []struct {
			Name string `json:"name"`
		} `json:"friends_v2"`
		Friends []struct {
			Name string `json:"name"`
		} `json:"friends"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("this isn't Facebook's friends file: %w", err)
	}
	list := doc.FriendsV2
	if len(list) == 0 {
		list = doc.Friends
	}
	if len(list) == 0 {
		return nil, errors.New("no friends in this file")
	}
	seen := map[string]bool{}
	var out []devicecontacts.Contact
	for _, f := range list {
		name := strings.TrimSpace(repairMojibake(f.Name))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, devicecontacts.Contact{Key: "name/" + strings.ToLower(name), Name: name})
	}
	return out, nil
}

// repairMojibake turns UTF-8 bytes escaped as Latin-1 code points back into text.
func repairMojibake(s string) string {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		if r > 0xff {
			return s
		}
		b = append(b, byte(r))
	}
	if utf8.Valid(b) {
		return string(b)
	}
	return s
}

// Import parses an export file and makes its contacts network's cards match it exactly.
func Import(ctx context.Context, st *store.Store, kind string, data []byte) (*devicecontacts.Result, error) {
	network, title, err := NetworkOf(kind)
	if err != nil {
		return nil, err
	}
	var contacts []devicecontacts.Contact
	switch kind {
	case LinkedIn:
		contacts, err = ParseLinkedIn(data)
	case Facebook:
		contacts, err = ParseFacebook(data)
	}
	if err != nil {
		return nil, err
	}
	res, err := devicecontacts.Sync(ctx, devicecontacts.Options{Network: network, Store: st}, "", contacts)
	if err != nil {
		return res, err
	}
	_, err = st.SetAccountState(ctx, devicecontacts.AccountID(network), devicecontacts.StateSynced, "",
		fmt.Sprintf("Imported %d people", res.Cards), title)
	return res, err
}

// Remove deletes an import's cards.
func Remove(ctx context.Context, st *store.Store, kind string) (*devicecontacts.Result, error) {
	network, _, err := NetworkOf(kind)
	if err != nil {
		return nil, err
	}
	return devicecontacts.Sync(ctx, devicecontacts.Options{Network: network, Store: st}, "", nil)
}
