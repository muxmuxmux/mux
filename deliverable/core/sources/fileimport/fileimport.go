// Package fileimport reads the directory exports the user picks.
package fileimport

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"most/core/store"
)

const (
	LinkedIn  = "linkedin_csv"
	Facebook  = "facebook_json"
	Instagram = "instagram_zip"

	LinkedInNetwork = "linkedin"
	FacebookNetwork = store.FacebookExportNetwork
)

// Record is one person in an export. Date is a calendar date without a time zone.
type Record struct {
	Key, Name, URL, Company, Position, Date   string
	Emails                                    []string
	Relation, Handle, FollowedOn, FollowingOn string
}

func NetworkOf(kind string) (network, relation string, err error) {
	switch kind {
	case LinkedIn:
		return LinkedInNetwork, "connection", nil
	case Facebook:
		return FacebookNetwork, "friend", nil
	case Instagram:
		return store.InstagramExportNetwork, "", nil
	default:
		return "", "", errors.New("Unknown file import")
	}
}

func ParseLinkedIn(data []byte) ([]Record, error) { return readLinkedIn(bytes.NewReader(data)) }

func readLinkedIn(input io.Reader) ([]Record, error) {
	// Find the header after LinkedIn's Notes preamble without altering the CSV records.
	br := bufio.NewReader(input)
	for {
		line, err := br.ReadString('\n')
		line = strings.TrimPrefix(line, "\xef\xbb\xbf")
		if strings.HasPrefix(strings.TrimSpace(line), "First Name,") {
			br = bufio.NewReader(io.MultiReader(strings.NewReader(line), br))
			break
		}
		if err != nil {
			return nil, errors.New("This file has no LinkedIn connections header")
		}
	}
	r := csv.NewReader(br)
	r.FieldsPerRecord = -1
	header, err := r.Read()
	if err != nil {
		return nil, err
	}
	col := map[string]int{}
	for i, h := range header {
		col[strings.TrimSpace(h)] = i
	}
	if _, ok := col["Last Name"]; !ok {
		return nil, errors.New("This file has no LinkedIn connections header")
	}
	get := func(rec []string, name string) string {
		if i, ok := col[name]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}
	out := []Record{}
	seen := map[string]int{}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		name := strings.TrimSpace(get(rec, "First Name") + " " + get(rec, "Last Name"))
		if name == "" {
			continue
		}
		row := Record{Name: name, URL: get(rec, "URL"), Company: get(rec, "Company"), Position: get(rec, "Position")}
		if email := get(rec, "Email Address"); email != "" {
			if addr, err := mail.ParseAddress(email); err == nil && addr.Address == email {
				row.Emails = []string{strings.ToLower(email)}
			}
		}
		if date := get(rec, "Connected On"); date != "" {
			for _, format := range []string{"2 Jan 2006", time.DateOnly} {
				if t, err := time.Parse(format, date); err == nil {
					row.Date = t.Format(time.DateOnly)
					break
				}
			}
		}
		if u, err := url.Parse(row.URL); err == nil && strings.HasPrefix(u.Path, "/in/") {
			row.Key = strings.ToLower(strings.Trim(u.Path[len("/in/"):], "/"))
		}
		if row.Key == "" {
			row.Key = "name/" + name + "/" + row.Date
		}
		row.Key = distinctKey(row.Key, seen)
		out = append(out, row)
	}
}

func ParseFacebook(data []byte) ([]Record, error) { return readFacebook(bytes.NewReader(data)) }

func readFacebook(input io.Reader) ([]Record, error) {
	type friend struct {
		Name      string `json:"name"`
		Timestamp int64  `json:"timestamp"`
	}
	var doc struct {
		FriendsV2 []friend `json:"friends_v2"`
		Friends   []friend `json:"friends"`
	}
	d := json.NewDecoder(input)
	if err := d.Decode(&doc); err != nil {
		return nil, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, errors.New("The Facebook friends file ends unexpectedly")
	}
	list := doc.FriendsV2
	if list == nil {
		list = doc.Friends
	}
	if list == nil {
		return nil, errors.New("This file has no Facebook friends list")
	}
	out := make([]Record, 0, len(list))
	seen := map[string]int{}
	for _, f := range list {
		name := strings.TrimSpace(repairMojibake(f.Name))
		if name == "" {
			continue
		}
		row := Record{Name: name}
		if f.Timestamp > 0 {
			row.Date = time.Unix(f.Timestamp, 0).UTC().Format(time.DateOnly)
		}
		row.Key = distinctKey("name/"+name+"/"+strconv.FormatInt(f.Timestamp, 10), seen)
		out = append(out, row)
	}
	return out, nil
}

func distinctKey(base string, seen map[string]int) string {
	n := seen[base]
	seen[base] = n + 1
	if n == 0 {
		return base
	}
	return base + "/" + strconv.Itoa(n)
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

// ErrNoSupportedEntries distinguishes a valid ZIP without the requested directory from a malformed one.
var ErrNoSupportedEntries = errors.New("This ZIP does not contain the requested directory file")

// archive uses the ZIP directory to find only the entry the import needs. No entry is extracted
// and all other ZIP data, including media and message history, is skipped.
func archive(r io.ReaderAt, size int64, kind string) ([]Record, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, err
	}
	if kind == Instagram {
		return readInstagramArchive(z)
	}
	var match *zip.File
	for _, file := range z.File {
		if file.FileInfo().IsDir() {
			continue
		}
		name := strings.ToLower(path.Base(file.Name))
		wanted := (kind == LinkedIn && name == "connections.csv") ||
			(kind == Facebook && (name == "friends.json" || name == "your_friends.json"))
		if !wanted {
			continue
		}
		if match != nil {
			return nil, errors.New("This ZIP contains more than one matching directory file")
		}
		match = file
	}
	if match == nil {
		return nil, ErrNoSupportedEntries
	}
	rc, err := match.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return readDirectory(rc, kind)
}

const maxDirectoryBytes = 32 << 20

func readDirectory(src io.Reader, kind string) ([]Record, error) {
	r := &io.LimitedReader{R: src, N: maxDirectoryBytes + 1}
	read := readLinkedIn
	if kind == Facebook {
		read = readFacebook
	}
	out, err := read(r)
	if r.N == 0 {
		return nil, errors.New("The directory file is too large")
	}
	return out, err
}

// Read accepts an extracted directory file or the provider's ZIP.
func Read(file io.ReadSeeker, kind string) ([]Record, error) {
	if _, _, err := NetworkOf(kind); err != nil {
		return nil, err
	}
	r := bufio.NewReader(file)
	head, _ := r.Peek(4)
	if bytes.HasPrefix(head, []byte("PK\x03\x04")) || bytes.HasPrefix(head, []byte("PK\x05\x06")) {
		size, err := file.Seek(0, io.SeekEnd)
		if err != nil {
			return nil, errors.New("Save the ZIP locally and pick it again")
		}
		if ra, ok := file.(io.ReaderAt); ok {
			return archive(ra, size, kind)
		}
		return nil, errors.New("This ZIP can't be opened as a local file")
	}
	if kind == Instagram {
		return nil, errors.New("Pick the Instagram JSON export ZIP")
	}
	return readDirectory(r, kind)
}

// Import applies a complete parsed file to one owner's directory.
func Import(ctx context.Context, st *store.Store, kind, owner string, records []Record) (store.FileImportStatus, error) {
	entries, err := DirectoryEntries(kind, owner, records)
	if err != nil {
		return store.FileImportStatus{}, err
	}
	return st.ReplaceFileImport(ctx, owner, entries)
}

func DirectoryEntries(kind, owner string, records []Record) ([]store.DirectoryEntry, error) {
	network, relation, err := NetworkOf(kind)
	if err != nil || records == nil {
		return nil, err
	}
	entries := make([]store.DirectoryEntry, 0, len(records))
	for _, row := range records {
		var keys [][2]string
		for _, email := range row.Emails {
			keys = append(keys, [2]string{"email", email})
		}
		extra := map[string]string{"export_date": row.Date, "export_company": row.Company, "export_position": row.Position, "export_url": row.URL}
		rowRelation := relation
		if kind == LinkedIn {
			extra["handle"] = store.LinkedInProfileSlug(row.URL)
		}
		if kind == Instagram {
			rowRelation = row.Relation
			extra["handle"] = row.Handle
			extra["export_followed_on"] = row.FollowedOn
			extra["export_following_on"] = row.FollowingOn
		}
		entries = append(entries, store.DirectoryEntry{
			Network: network, NativeID: fmt.Sprintf("owner/%d:%s/%s", len(owner), owner, row.Key), Name: row.Name,
			Keys: keys, Relation: rowRelation, Extra: extra,
		})
	}
	return entries, nil
}
