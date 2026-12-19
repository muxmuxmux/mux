package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"sync"

	"most/core/store"
)

type metaArchiveBinding struct {
	AccountID      string `json:"account_id"`
	Profile        string `json:"profile"`
	OperationKey   string `json:"operation_key"`
	ManifestDigest string `json:"manifest_digest"`
	PartCount      int    `json:"part_count"`
}

type metaArchiveResolution struct {
	Found      bool                      `json:"found"`
	Collection *store.FileArchiveHistory `json:"collection,omitempty"`
}

func validMetaArchiveDigest(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	for _, ch := range value {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return false
		}
	}
	return true
}

func (b metaArchiveBinding) key() string {
	// The two suffixes are fixed-length digests. Keep the file list separate:
	// changed manifests must conflict with a receipt for the same operation.
	sum := sha256.Sum256([]byte("mux/meta-archive-binding/v1\n" + b.AccountID + "\n" + b.Profile + "\n" + b.OperationKey))
	return hex.EncodeToString(sum[:])
}

func (c *Core) resolveMetaArchiveBinding(b metaArchiveBinding, bind bool) (metaArchiveResolution, error) {
	if !validMetaArchiveDigest(b.OperationKey) || !validMetaArchiveDigest(b.ManifestDigest) || b.PartCount < 1 || b.PartCount > 1000 {
		return metaArchiveResolution{}, errors.New("Invalid archive binding")
	}
	if !c.verifyMetaExportProfile(b.AccountID, b.Profile) {
		return metaArchiveResolution{}, errors.New("Verify the linked Meta account first")
	}
	key := b.key()
	if !bind {
		row, found, err := c.Store.LookupMetaArchiveCollection(c.ctx, b.AccountID, key, b.ManifestDigest, b.PartCount)
		if err != nil || !found {
			return metaArchiveResolution{}, err
		}
		if row.OperationBinding != b.OperationKey {
			return metaArchiveResolution{}, store.ErrMetaArchiveCollection
		}
		return metaArchiveResolution{Found: true, Collection: &row}, nil
	}
	c.metaArchiveWork.commit.Lock()
	defer c.metaArchiveWork.commit.Unlock()
	if !c.verifyMetaExportProfile(b.AccountID, b.Profile) {
		return metaArchiveResolution{}, errors.New("Verify the linked Meta account first")
	}
	row, err := c.Store.BindMetaArchiveCollection(c.ctx, b.AccountID, key, b.ManifestDigest, b.PartCount, b.OperationKey)
	if err != nil {
		return metaArchiveResolution{}, err
	}
	c.fileExportStatusChanged(b.AccountID)
	return metaArchiveResolution{Found: true, Collection: &row}, nil
}

type metaArchivePartSlot struct {
	owner, key string
	index      int
}

type metaArchiveWork struct {
	mu     sync.Mutex
	active map[metaArchivePartSlot]struct{}
	commit sync.Mutex
}

func (w *metaArchiveWork) admit(slot metaArchivePartSlot) (func(), bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, busy := w.active[slot]; busy || len(w.active) >= 2 {
		return nil, false
	}
	if w.active == nil {
		w.active = make(map[metaArchivePartSlot]struct{})
	}
	w.active[slot] = struct{}{}
	return func() {
		w.mu.Lock()
		delete(w.active, slot)
		w.mu.Unlock()
	}, true
}

func metaPartVerified(p store.FileArchivePart) bool {
	return p.ImportedAt > 0 && validMetaArchiveDigest(p.ContentDigest) &&
		(p.State == "imported" || p.State == "checked")
}

func metaPartResult(row store.FileArchiveHistory, index int) map[string]string {
	return map[string]string{
		"status": "imported", "archive_key": row.Key, "collection_state": row.State,
		"completed_parts": strconv.Itoa(row.CompletedParts), "part_count": strconv.Itoa(row.PartCount),
		"part_state": row.Parts[index-1].State,
	}
}
