package fileimport

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/mail"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"most/core/store"
)

const facebookOwnerFile = "personal_information/profile_information/profile_information.json"
const maxFacebookOwnerBytes = 1 << 20

var ErrFacebookOwnerFile = errors.New("Couldn't verify the Facebook account-holder profile")
var facebookProfileSlug = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.]{0,99}$`)
var facebookProfileID = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)

type FacebookOwnerProfile struct {
	Profile   store.FacebookArchiveProfile
	NumericID string
}

// ReadFacebookOwnerProfile only opens the account-holder section. It leaves
// unrelated messages, media, profile-picture posts and other fields untouched.
func ReadFacebookOwnerProfile(src io.ReadSeeker) (*FacebookOwnerProfile, error) {
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return nil, ErrFacebookOwnerFile
	}
	r := bufio.NewReader(src)
	head, _ := r.Peek(4)
	if !bytes.Equal(head, []byte("PK\x03\x04")) && !bytes.Equal(head, []byte("PK\x05\x06")) {
		return nil, nil
	}
	size, err := src.Seek(0, io.SeekEnd)
	ra, ok := src.(io.ReaderAt)
	if err != nil || !ok {
		return nil, ErrFacebookOwnerFile
	}
	z, err := zip.NewReader(ra, size)
	if err != nil {
		return nil, ErrFacebookOwnerFile
	}
	var section *zip.File
	for _, file := range z.File {
		name := file.Name
		if name != facebookOwnerFile && !strings.HasSuffix(name, "/"+facebookOwnerFile) {
			continue
		}
		if section != nil || !file.Mode().IsRegular() || path.Clean(name) != name || strings.HasPrefix(name, "/") ||
			strings.HasPrefix(name, "../") || strings.ContainsAny(name, "\\\x00") || file.UncompressedSize64 > maxFacebookOwnerBytes {
			return nil, ErrFacebookOwnerFile
		}
		section = file
	}
	if section == nil {
		return nil, nil
	}
	rd, err := section.Open()
	if err != nil {
		return nil, ErrFacebookOwnerFile
	}
	defer rd.Close()
	data, err := io.ReadAll(io.LimitReader(rd, maxFacebookOwnerBytes+1))
	if err != nil || len(data) > maxFacebookOwnerBytes {
		return nil, ErrFacebookOwnerFile
	}
	return parseFacebookOwner(data)
}

func parseFacebookOwner(data []byte) (*FacebookOwnerProfile, error) {
	var doc struct {
		Profile *struct {
			URI  string `json:"profile_uri"`
			Name struct {
				Full   string `json:"full_name"`
				First  string `json:"first_name"`
				Middle string `json:"middle_name"`
				Last   string `json:"last_name"`
			} `json:"name"`
			Birthday *store.FacebookBirthday `json:"birthday"`
			Emails   struct {
				Current []string `json:"emails"`
			} `json:"emails"`
			Gender struct {
				Option string `json:"gender_option"`
			} `json:"gender"`
			PreviousNames []struct {
				Name string `json:"name"`
			} `json:"previous_names"`
			Registration int64 `json:"registration_timestamp"`
		} `json:"profile_v2"`
	}
	if !utf8.Valid(data) || !uniqueFacebookOwnerJSON(data) || json.Unmarshal(data, &doc) != nil || doc.Profile == nil {
		return nil, ErrFacebookOwnerFile
	}
	raw := doc.Profile
	uri, id := canonicalFacebookOwnerURI(raw.URI)
	if uri == "" {
		return nil, ErrFacebookOwnerFile
	}
	name := facebookOwnerText(raw.Name.Full, 200)
	if name == "" {
		var parts []string
		for _, v := range []string{raw.Name.First, raw.Name.Middle, raw.Name.Last} {
			if x := facebookOwnerText(v, 100); x != "" {
				parts = append(parts, x)
			}
		}
		name = facebookOwnerText(strings.Join(parts, " "), 200)
	}
	p := store.FacebookArchiveProfile{Source: "facebook_archive", ProfileURI: uri, Name: name, Gender: facebookOwnerText(raw.Gender.Option, 80)}
	if len(raw.Emails.Current) == 1 {
		email := strings.TrimSpace(raw.Emails.Current[0])
		if addr, err := mail.ParseAddress(email); err == nil && addr.Address == email && len(email) <= 254 {
			p.Email = email
		}
	}
	if b := raw.Birthday; b != nil && b.Year >= 0 && b.Year <= 9999 && b.Month >= 1 && b.Month <= 12 && b.Day >= 1 && b.Day <= 31 {
		year := b.Year
		if year == 0 {
			year = 2000
		}
		if t := time.Date(year, time.Month(b.Month), b.Day, 0, 0, 0, 0, time.UTC); t.Day() == b.Day && int(t.Month()) == b.Month {
			p.Birthday = b
		}
	}
	if raw.Registration > 0 && raw.Registration <= 253402300799 {
		p.RegistrationTimestamp = raw.Registration
	}
	if len(raw.PreviousNames) <= 64 {
		for _, row := range raw.PreviousNames {
			if n := facebookOwnerText(row.Name, 200); n != "" && !slices.Contains(p.PreviousNames, n) {
				p.PreviousNames = append(p.PreviousNames, n)
			}
		}
	}
	return &FacebookOwnerProfile{p, id}, nil
}

// Reject duplicate object fields before decoding identity-bearing values.
func uniqueFacebookOwnerJSON(data []byte) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if !facebookOwnerJSONValue(d, 0) {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}

func facebookOwnerJSONValue(d *json.Decoder, depth int) bool {
	if depth > 32 {
		return false
	}
	token, err := d.Token()
	if err != nil {
		return false
	}
	switch token {
	case json.Delim('{'):
		keys := make(map[string]bool)
		for d.More() {
			token, err := d.Token()
			key, ok := token.(string)
			if err != nil || !ok || keys[key] || !facebookOwnerJSONValue(d, depth+1) {
				return false
			}
			keys[key] = true
		}
		end, err := d.Token()
		return err == nil && end == json.Delim('}')
	case json.Delim('['):
		for d.More() {
			if !facebookOwnerJSONValue(d, depth+1) {
				return false
			}
		}
		end, err := d.Token()
		return err == nil && end == json.Delim(']')
	case json.Delim('}'), json.Delim(']'):
		return false
	default:
		return true
	}
}

func facebookOwnerText(raw string, max int) string {
	v := strings.Join(strings.Fields(repairMojibake(raw)), " ")
	if utf8.RuneCountInString(v) > max || strings.ContainsRune(v, 0) {
		return ""
	}
	return v
}

func canonicalFacebookOwnerURI(raw string) (uri, id string) {
	if len(raw) > 512 {
		return "", ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Fragment != "" || u.RawPath != "" ||
		raw != strings.TrimSpace(raw) || strings.Contains(raw, "#") {
		return "", ""
	}
	host := strings.ToLower(u.Host)
	if host != "www.facebook.com" && host != "facebook.com" {
		return "", ""
	}
	if u.Path == "/profile.php" {
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil || len(q) != 1 || len(q["id"]) != 1 || !facebookProfileID.MatchString(q.Get("id")) || u.RawQuery != "id="+q.Get("id") {
			return "", ""
		}
		return "https://www.facebook.com/profile.php?id=" + q.Get("id"), q.Get("id")
	}
	slug := strings.TrimPrefix(u.Path, "/")
	if u.RawQuery != "" || u.ForceQuery || !facebookProfileSlug.MatchString(slug) {
		return "", ""
	}
	slug = strings.ToLower(slug)
	if facebookProfileID.MatchString(slug) {
		return "https://www.facebook.com/" + slug, slug
	}
	if slices.Contains([]string{"profile.php", "login", "login.php", "checkpoint", "settings", "help", "recover", "groups", "pages", "marketplace", "watch", "friends", "home.php", "search", "messages"}, slug) {
		return "", ""
	}
	return "https://www.facebook.com/" + slug, ""
}
