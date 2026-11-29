package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.mau.fi/mautrix-meta/pkg/metaid"
	"most/core/sources/exports"
	"most/core/sources/fileimport"
	"most/core/store"
)

type providerArchiveRequest struct {
	AccountID   string `json:"account_id"`
	ArchiveKey  string `json:"archive_key"`
	KeepWaiting bool   `json:"keep_waiting"`
	Incremental bool   `json:"incremental"`
	URL         string `json:"url"`
	Cookie      string `json:"cookie"`
	UserAgent   string `json:"user_agent"`
}

func metaExportProfileDigest(network, providerID string) string {
	if providerID == "" || strings.Trim(providerID, "0123456789") != "" {
		return ""
	}
	hash := sha256.Sum256([]byte(network + "/profile\n" + providerID))
	return hex.EncodeToString(hash[:])
}

func (c *Core) verifyMetaExportProfile(owner, evidence string) bool {
	if len(evidence) != sha256.Size*2 {
		return false
	}
	account, err := c.Store.GetAccount(c.ctx, owner)
	if err != nil || account == nil {
		return false
	}
	var identity string
	switch account.Network {
	case "messenger":
		// The Meta bridge verifies c_user against this login ID at login.
		identity = account.LoginID
	case "instagram":
		// The bridge login ID is Instagram's EIMU. The authenticated
		// Instagram web cookie uses the corresponding original profile ID.
		login, err := c.bridgeLogin(account)
		if err != nil {
			return false
		}
		meta, _ := login.Metadata.(*metaid.UserLoginMetadata)
		if meta == nil {
			return false
		}
		identity = meta.IGID
	default:
		return false
	}
	expected := metaExportProfileDigest(account.Network, identity)
	return subtle.ConstantTimeCompare([]byte(expected), []byte(evidence)) == 1
}

func archiveDownloadHosts(kind string) []string {
	switch kind {
	case fileimport.LinkedIn:
		return []string{"www.linkedin.com"}
	case fileimport.Facebook:
		return []string{"accountscenter.facebook.com", "www.facebook.com", "m.facebook.com", "facebook.com"}
	case fileimport.Instagram:
		return []string{"accountscenter.instagram.com", "www.instagram.com", "m.instagram.com", "instagram.com"}
	}
	return nil
}

func (c *Core) importProviderArchive(p providerArchiveRequest) (map[string]string, error) {
	kind, err := c.fileImportKind(p.AccountID)
	if err != nil {
		return nil, err
	}
	status, err := c.Store.FileImportStatus(c.ctx, store.FileImportAccountID(p.AccountID))
	if err != nil || (status.ExportState != store.FileExportWaiting && status.ExportState != store.FileExportComplete) {
		return nil, errors.New("Accept export setup for this account first")
	}
	u, ok := exports.HTTPS(p.URL)
	hosts := archiveDownloadHosts(kind)
	if !ok || len(p.URL) > 16384 || u.Fragment != "" || !slices.Contains(hosts, u.Hostname()) ||
		!strings.HasPrefix(u.Path, "/") || len(p.Cookie) > 16384 || len(p.UserAgent) > 1024 {
		return map[string]string{"issue": "link"}, nil
	}
	endpoints := exports.Endpoints{Downloads: hosts}
	client := endpoints.Client(nil, nil, 20*time.Second, exports.ErrSignIn)
	redirect := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Hostname() != u.Hostname() {
			req.Header.Del("Cookie")
		}
		return redirect(req, via)
	}
	header := http.Header{"User-Agent": {p.UserAgent}, "Accept": {"application/zip, application/octet-stream"}}
	if p.Cookie != "" {
		header.Set("Cookie", p.Cookie)
	}
	if kind == fileimport.LinkedIn && !c.verifyLinkedInExportProfile(p.AccountID, p.Cookie, p.UserAgent) {
		return map[string]string{"issue": "account"}, nil
	}
	if kind == fileimport.Facebook || kind == fileimport.Instagram {
		field, network := "c_user", "messenger"
		if kind == fileimport.Instagram {
			field, network = "ds_user_id", "instagram"
		}
		request := http.Request{Header: header}
		cookies := request.CookiesNamed(field)
		if len(cookies) != 1 || !c.verifyMetaExportProfile(p.AccountID, metaExportProfileDigest(network, cookies[0].Value)) {
			return map[string]string{"issue": "account"}, nil
		}
	}
	ctx, cancel := context.WithTimeout(c.ctx, 90*time.Second)
	defer cancel()
	archive, err := exports.OpenZipRanges(ctx, client, u.String(), header)
	if err != nil {
		issue := "download"
		switch {
		case errors.Is(err, exports.ErrNoRanges):
			issue = "ranges"
		case errors.Is(err, exports.ErrSignIn):
			issue = "sign_in"
		case errors.Is(err, exports.ErrArchiveUnavailable):
			issue = "unavailable"
		}
		return map[string]string{"issue": issue}, nil
	}
	switch kind {
	case fileimport.LinkedIn:
		_, err = c.importLinkedInArchive(p.AccountID, archive, p.ArchiveKey, p.KeepWaiting)
	case fileimport.Facebook, fileimport.Instagram:
		var records []fileimport.Record
		records, err = fileimport.Read(archive, kind)
		if err == nil {
			entries, convertErr := fileimport.DirectoryEntries(kind, p.AccountID, records)
			err = convertErr
			if err == nil {
				content := sha256.New()
				err = json.NewEncoder(content).Encode(records)
				if err != nil {
					return map[string]string{"issue": "archive"}, nil
				}
				digest := hex.EncodeToString(content.Sum(nil))
				key := p.ArchiveKey
				if key == "" {
					key = digest
				}
				_, changed, err := c.Store.ApplyReadyMetaArchive(ctx, p.AccountID, entries,
					store.MetaArchiveReceipt{Key: key, ContentDigest: digest}, p.Incremental)
				if err != nil {
					return map[string]string{"issue": "archive"}, nil
				}
				if changed {
					c.fileImportChanged(p.AccountID)
				}
				return map[string]string{"status": "imported", "archive_key": key}, nil
			}
		}
	default:
		return nil, errors.New("Unsupported export account")
	}
	if err != nil {
		return map[string]string{"issue": "archive"}, nil
	}
	return map[string]string{"status": "imported"}, nil
}
