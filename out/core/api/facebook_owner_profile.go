package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"

	"most/core/sources/fileimport"
	"most/core/store"
)

type facebookOwnerPreview struct {
	State  string   `json:"state"`
	Fields []string `json:"fields"`
	People int      `json:"people"`
	Digest string   `json:"owner_profile_digest,omitempty"`
}

func (c *Core) openFacebookPreviewFile(fd int, path string) (*os.File, error) {
	file, err := openImport(fd, path, "facebook-export")
	if err != nil {
		return nil, err
	}
	if fd <= 0 {
		return file, nil
	}
	staged, err := stageMetaPickerStream(c.ctx, file, c.cfg.CacheDir, maxMetaPickerStream, metaPickerIdle)
	if err != nil || staged != file {
		_ = file.Close()
	}
	return staged, err
}

func (c *Core) facebookOwnerProfile(file io.ReadSeeker, owner string) (*store.FacebookArchiveProfile, string, facebookOwnerPreview, error) {
	preview := facebookOwnerPreview{State: "not_present", Fields: []string{}}
	account, err := c.Store.GetAccount(c.ctx, owner)
	if err != nil {
		return nil, "", preview, err
	}
	if account == nil || account.Network != "messenger" || account.LoginID == "" {
		return nil, "", preview, errors.New("Choose a linked Messenger account")
	}
	raw, err := fileimport.ReadFacebookOwnerProfile(file)
	if err != nil || raw == nil {
		return nil, "", preview, err
	}
	if raw.NumericID != "" && raw.NumericID != account.LoginID {
		preview.State = "mismatch"
		return nil, "", preview, nil
	}
	profile := raw.Profile
	preview.State, profile.Verification = "archive_only", "archive_only"
	if raw.NumericID != "" {
		preview.State, profile.Verification = "verified", "linked_account"
	}
	for _, f := range []struct {
		name string
		has  bool
	}{
		{"profile_uri", profile.ProfileURI != ""}, {"name", profile.Name != ""}, {"email", profile.Email != ""}, {"birthday", profile.Birthday != nil},
		{"gender", profile.Gender != ""}, {"previous_names", len(profile.PreviousNames) > 0}, {"registration_timestamp", profile.RegistrationTimestamp != 0},
	} {
		if f.has {
			preview.Fields = append(preview.Fields, f.name)
		}
	}
	content, err := json.Marshal(struct {
		Owner   string
		Login   string
		Profile store.FacebookArchiveProfile
	}{owner, account.LoginID, profile})
	if err != nil {
		return nil, "", preview, err
	}
	sum := sha256.Sum256(content)
	preview.Digest = hex.EncodeToString(sum[:])
	return &profile, account.LoginID, preview, nil
}

func facebookOwnerReviewDigest(profileDigest string, rows []fileimport.Record) (string, error) {
	hash := sha256.New()
	if err := json.NewEncoder(hash).Encode(profileDigest); err != nil {
		return "", err
	}
	if err := json.NewEncoder(hash).Encode(rows); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func (c *Core) previewFacebookOwner(owner string, fd int, path string) (facebookOwnerPreview, error) {
	file, err := c.openFacebookPreviewFile(fd, path)
	if err != nil {
		return facebookOwnerPreview{}, err
	}
	defer file.Close()
	profile, _, preview, err := c.facebookOwnerProfile(file, owner)
	if err != nil {
		return preview, err
	}
	if preview.State == "mismatch" {
		return preview, nil
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return preview, fileimport.ErrFacebookOwnerFile
	}
	rows, err := fileimport.Read(file, fileimport.Facebook)
	if errors.Is(err, fileimport.ErrNoSupportedEntries) && profile != nil {
		err = nil
	}
	preview.People = len(rows)
	if err == nil && profile != nil {
		preview.Digest, err = facebookOwnerReviewDigest(preview.Digest, rows)
	}
	return preview, err
}

func (c *Core) applyReviewedFacebookOwner(file io.ReadSeeker, owner, expected string, incremental bool) (store.FileImportStatus, error) {
	profile, login, preview, err := c.facebookOwnerProfile(file, owner)
	if err != nil {
		return store.FileImportStatus{}, err
	}
	if preview.State == "mismatch" {
		return store.FileImportStatus{}, store.ErrFacebookProfileOwner
	}
	if profile == nil || len(expected) != sha256.Size*2 {
		return store.FileImportStatus{}, errors.New("The Facebook profile changed. Review the archive again")
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return store.FileImportStatus{}, fileimport.ErrFacebookOwnerFile
	}
	rows, err := fileimport.Read(file, fileimport.Facebook)
	var entries []store.DirectoryEntry
	if !errors.Is(err, fileimport.ErrNoSupportedEntries) {
		if err != nil {
			return store.FileImportStatus{}, err
		}
		entries, err = fileimport.DirectoryEntries(fileimport.Facebook, owner, rows)
		if err != nil {
			return store.FileImportStatus{}, err
		}
	}
	digest, err := facebookOwnerReviewDigest(preview.Digest, rows)
	if err != nil {
		return store.FileImportStatus{}, err
	}
	if subtle.ConstantTimeCompare([]byte(expected), []byte(digest)) != 1 {
		return store.FileImportStatus{}, errors.New("The Facebook profile or friends list changed. Review the archive again")
	}

	res, err := c.Store.ApplyFacebookArchiveProfile(c.ctx, owner, login, *profile, entries, incremental)
	if err != nil {
		return res, err
	}
	c.fileImportChanged(owner)
	if entries != nil {
		if match, err := c.matchImport(owner); err == nil {
			res.Match = &match
		}
	}
	return res, nil
}
