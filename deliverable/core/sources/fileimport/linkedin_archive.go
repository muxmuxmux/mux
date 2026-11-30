package fileimport

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"io"
	"path"
	"strings"
	"time"

	"most/core/store"
)

type LinkedInArchive struct {
	Connections []Record
	History     map[string][]store.LinkedInArchiveEntry
	ContentHash string
}

// ReadLinkedInArchive reads the supported sections before the account is updated.
func ReadLinkedInArchive(file io.ReadSeeker) (LinkedInArchive, error) {
	r := bufio.NewReader(file)
	magic, _ := r.Peek(4)
	if !bytes.Equal(magic, []byte("PK\x03\x04")) && !bytes.Equal(magic, []byte("PK\x05\x06")) {
		hash := sha256.New()
		connections, err := readDirectory(io.TeeReader(r, hash), LinkedIn)
		if err != nil {
			return LinkedInArchive{}, err
		}
		return LinkedInArchive{Connections: connections, ContentHash: linkedInContentHash(map[string][]byte{
			"connections.csv": hash.Sum(nil),
		})}, nil
	}
	ra, ok := file.(io.ReaderAt)
	if !ok {
		return LinkedInArchive{}, errors.New("Save the LinkedIn ZIP locally and pick it again")
	}
	size, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return LinkedInArchive{}, err
	}
	z, err := zip.NewReader(ra, size)
	if err != nil {
		return LinkedInArchive{}, err
	}
	result := LinkedInArchive{History: make(map[string][]store.LinkedInArchiveEntry)}
	hashes := make(map[string][]byte)
	for _, entry := range z.File {
		name := strings.ToLower(path.Base(entry.Name))
		if entry.FileInfo().IsDir() || (name != "connections.csv" && name != "messages.csv" && name != "invitations.csv") {
			continue
		}
		if _, seen := hashes[name]; seen {
			return LinkedInArchive{}, errors.New("The LinkedIn ZIP contains a section more than once")
		}
		hash := sha256.New()
		if err := result.readSection(entry, name, hash); err != nil {
			return LinkedInArchive{}, err
		}
		hashes[name] = hash.Sum(nil)
	}
	if len(hashes) == 0 {
		return LinkedInArchive{}, errors.New("No supported LinkedIn CSV found")
	}
	result.ContentHash = linkedInContentHash(hashes)
	return result, nil
}

func linkedInContentHash(hashes map[string][]byte) string {
	hash := sha256.New()
	for _, name := range []string{"connections.csv", "messages.csv", "invitations.csv"} {
		if section, ok := hashes[name]; ok {
			io.WriteString(hash, name)
			hash.Write(section)
		}
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func (a *LinkedInArchive) readSection(file *zip.File, name string, hash io.Writer) error {
	r, err := file.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	content := io.TeeReader(r, hash)
	if name == "connections.csv" {
		a.Connections, err = readDirectory(content, LinkedIn)
		return err
	}
	const maxHistoryBytes = 128 << 20
	if file.UncompressedSize64 > maxHistoryBytes {
		return errors.New("The LinkedIn history file is too large")
	}
	input := &io.LimitedReader{R: content, N: maxHistoryBytes + 1}
	kind := store.LinkedInArchiveMessage
	if name == "invitations.csv" {
		kind = store.LinkedInArchiveInvitation
	}
	a.History[kind], err = readLinkedInHistory(input, kind)
	if input.N == 0 {
		return errors.New("The LinkedIn history file is too large")
	}
	return err
}

func readLinkedInHistory(input io.Reader, kind string) ([]store.LinkedInArchiveEntry, error) {
	r := csv.NewReader(input)
	r.FieldsPerRecord = -1
	header, err := r.Read()
	if err != nil {
		return nil, err
	}
	column := make(map[string]int, len(header))
	for i, name := range header {
		column[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(name, "\ufeff")))] = i
	}
	required := []string{"conversation id", "date", "from", "to", "content"}
	if kind == store.LinkedInArchiveInvitation {
		required = []string{"sent at", "from", "to", "direction"}
	}
	for _, name := range required {
		if _, ok := column[name]; !ok {
			return nil, errors.New("The LinkedIn history file has an unrecognized header")
		}
	}
	var out []store.LinkedInArchiveEntry
	for {
		record, err := r.Read()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		get := func(name string) string {
			i, ok := column[name]
			if !ok || i >= len(record) {
				return ""
			}
			return strings.TrimSpace(record[i])
		}
		var row store.LinkedInArchiveEntry
		if kind == store.LinkedInArchiveMessage {
			switch strings.ToLower(get("is message draft")) {
			case "yes", "true", "1":
				continue
			}
			row = store.LinkedInArchiveEntry{
				Conversation: get("conversation id"), Title: get("conversation title"), Timestamp: linkedInTimestamp(get("date")),
				From: get("from"), To: get("to"), FromURL: get("sender profile url"), ToURL: get("recipient profile urls"),
				Subject: get("subject"), Text: get("content"),
			}
		} else {
			row = store.LinkedInArchiveEntry{
				Timestamp: linkedInTimestamp(get("sent at")), From: get("from"), To: get("to"), Direction: get("direction"),
				FromURL: get("inviterprofileurl"), ToURL: get("inviteeprofileurl"), Text: get("message"),
			}
		}
		if row.Timestamp == 0 {
			return nil, errors.New("A LinkedIn history row has an unrecognized date")
		}
		out = append(out, row)
	}
}

func linkedInTimestamp(value string) int64 {
	for _, layout := range []string{
		"2006-01-02 15:04:05 MST", time.RFC3339, "2006-01-02 15:04:05 -0700",
		"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02", "1/2/06, 3:04 PM",
		"Jan 2, 2006, 3:04 PM", "Jan 2, 2006", "2 Jan 2006"} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}
