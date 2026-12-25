package store

import (
	"context"
	"database/sql"
	"errors"
)

// FileArchivePart is a receipt for supported data read from one verified collection part.
// URLs and provider authentication never belong in these durable receipts.
type FileArchivePart struct {
	Index         int    `json:"index"`
	State         string `json:"state"`
	ContentDigest string `json:"content_digest,omitempty"`
	ImportedAt    int64  `json:"imported_at,omitempty"`
	People        int    `json:"people"`
}

// ErrMetaArchiveCollection means a file cannot be assigned to the verified collection.
var ErrMetaArchiveCollection = errors.New("The verified archive file list or part identity changed")

func validMetaCollection(key, manifest string, count int) bool {
	return validLinkedInDigest(key) && validLinkedInDigest(manifest) && count >= 1 && count <= 1000
}

// LookupMetaArchiveCollection finds only a stored exact receipt. It never
// allocates an attempt or infers an older collection from its manifest.
func (s *Store) LookupMetaArchiveCollection(ctx context.Context, owner, key, manifest string, count int) (FileArchiveHistory, bool, error) {
	if !validMetaCollection(key, manifest, count) {
		return FileArchiveHistory{}, false, ErrMetaArchiveCollection
	}
	row, err := archiveHistoryRow(ctx, s.queryer(), FileImportAccountID(owner), key)
	if err != nil || row.ManifestDigest == "" {
		return FileArchiveHistory{}, false, err
	}
	if row.Key != key || row.ManifestDigest != manifest || row.PartCount != count || len(row.Parts) != count {
		return FileArchiveHistory{}, false, ErrMetaArchiveCollection
	}
	for i, part := range row.Parts {
		if part.Index != i+1 {
			return FileArchiveHistory{}, false, ErrMetaArchiveCollection
		}
	}
	if _, err = recoverObservedMetaArchiveState(&row); err != nil {
		return FileArchiveHistory{}, false, err
	}

	return row, true, nil
}

// Earlier builds could replace a stored collection's state with a ready-card
// observation. Recover it only from its own numbered parts and durable receipts.
func recoverObservedMetaArchiveState(row *FileArchiveHistory) (bool, error) {
	if row.State != "ready" {
		return false, nil
	}
	if !validMetaCollection(row.Key, row.ManifestDigest, row.PartCount) || len(row.Parts) != row.PartCount {
		return false, ErrMetaArchiveCollection
	}
	completed := 0
	for index, part := range row.Parts {
		if part.Index != index+1 {
			return false, ErrMetaArchiveCollection
		}
		switch part.State {
		case "imported", "checked":
			if part.ImportedAt <= 0 || !validLinkedInDigest(part.ContentDigest) {
				return false, ErrMetaArchiveCollection
			}
			completed++
		default:
			if part.ImportedAt != 0 || part.ContentDigest != "" {
				return false, ErrMetaArchiveCollection
			}
		}
	}
	allParts := completed == row.PartCount
	if row.CompletedParts != completed || (row.ImportedAt > 0) != allParts || row.ImportedAt < 0 {
		return false, ErrMetaArchiveCollection
	}
	row.State = "partial"
	if allParts {
		row.State = "complete"
	}
	return true, nil
}

// MetaArchiveCollection starts or reads an immutable collection. Callers without a provider
// archive identity must supply a fresh opaque key for each verified ready-card transition.
func (s *Store) MetaArchiveCollection(ctx context.Context, owner, key, manifest string, count int) (FileArchiveHistory, error) {
	return s.metaArchiveCollection(ctx, owner, key, manifest, count, "", true)
}

// InspectMetaArchiveCollection describes a verified file list without recording an import
// attempt, changing export status or creating durable history for an unseen selection.
func (s *Store) InspectMetaArchiveCollection(ctx context.Context, owner, key, manifest string, count int) (FileArchiveHistory, error) {
	return s.metaArchiveCollection(ctx, owner, key, manifest, count, "", false)
}

// BindMetaArchiveCollection marks a receipt as attached to an exact verified operation.
func (s *Store) BindMetaArchiveCollection(ctx context.Context, owner, key, manifest string, count int, operation string) (FileArchiveHistory, error) {
	if !validLinkedInDigest(operation) {
		return FileArchiveHistory{}, ErrMetaArchiveCollection
	}
	return s.metaArchiveCollection(ctx, owner, key, manifest, count, operation, true)
}

func (s *Store) metaArchiveCollection(ctx context.Context, owner, key, manifest string, count int, operation string, create bool) (FileArchiveHistory, error) {
	if !validMetaCollection(key, manifest, count) {
		return FileArchiveHistory{}, errors.New("Invalid provider archive collection")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return FileArchiveHistory{}, err
	}
	defer tx.Rollback()
	network, err := fileExportOwnerNetwork(ctx, tx, owner)
	if err != nil {
		return FileArchiveHistory{}, err
	}
	if network != "messenger" && network != "instagram" {
		return FileArchiveHistory{}, errors.New("Pick a Meta account for this archive")
	}
	id := FileImportAccountID(owner)
	status, err := loadFileImportStatus(ctx, tx, id)
	if err != nil {
		return FileArchiveHistory{}, err
	}
	if status.ExportState == "" {
		return FileArchiveHistory{}, errors.New("Accept this export setup first")
	}
	row, err := archiveHistoryRow(ctx, tx, id, key)
	if err != nil {
		return FileArchiveHistory{}, err
	}
	if row.ManifestDigest != "" {
		if row.ManifestDigest != manifest || row.PartCount != count || create && row.OperationBinding != operation {
			return FileArchiveHistory{}, ErrMetaArchiveCollection
		}
		recovered, err := recoverObservedMetaArchiveState(&row)
		if err != nil {
			return FileArchiveHistory{}, err
		}
		if recovered && create {
			if err = saveArchiveHistory(ctx, tx, id, row); err != nil {
				return FileArchiveHistory{}, err
			}
		}
	} else {
		if row.ImportedAt != 0 {
			return FileArchiveHistory{}, errors.New("This archive already has a single-file receipt")
		}
		row.ManifestDigest, row.PartCount, row.State = manifest, count, "ready"
		row.Parts = make([]FileArchivePart, count)
		for i := range row.Parts {
			row.Parts[i] = FileArchivePart{Index: i + 1, State: "pending"}
		}
		if !create {
			return row, tx.Commit()
		}
		row.State, row.OperationBinding = "partial", operation
		if err = supersedeUnverifiedCollections(ctx, tx, id, key); err != nil {
			return FileArchiveHistory{}, err
		}
		if err = saveArchiveHistory(ctx, tx, id, row); err != nil {
			return FileArchiveHistory{}, err
		}
		status.ExportState, status.ExportIssue, status.ExportDetail, status.ExportArchiveKey = FileExportWaiting, "", "", key
		if err = writeFileImportStatus(ctx, tx, id, status); err != nil {
			return FileArchiveHistory{}, err
		}
	}
	return row, tx.Commit()
}

func metaCollectionRow(ctx context.Context, tx *sql.Tx, id string, receipt *MetaArchiveReceipt) (FileArchiveHistory, error) {
	if !validMetaCollection(receipt.CollectionKey, receipt.ManifestDigest, receipt.PartCount) || receipt.PartIndex < 1 || receipt.PartIndex > receipt.PartCount {
		return FileArchiveHistory{}, errors.New("Invalid provider archive part")
	}
	row, err := archiveHistoryRow(ctx, tx, id, receipt.CollectionKey)
	if err != nil {
		return FileArchiveHistory{}, err
	}
	if row.ManifestDigest != receipt.ManifestDigest || row.PartCount != receipt.PartCount || len(row.Parts) != receipt.PartCount {
		return FileArchiveHistory{}, ErrMetaArchiveCollection
	}
	return row, nil
}

func recordMetaCollectionPart(ctx context.Context, tx *sql.Tx, id string, receipt *MetaArchiveReceipt, status *FileImportStatus, incoming int) error {
	row, err := metaCollectionRow(ctx, tx, id, receipt)
	if err != nil {
		return err
	}
	part := &row.Parts[receipt.PartIndex-1]
	if part.ImportedAt > 0 && part.ContentDigest != receipt.ContentDigest {
		return ErrMetaArchiveCollection
	}
	state := "imported"
	if incoming == 0 {
		state = "checked"
	}
	*part = FileArchivePart{Index: receipt.PartIndex, State: state, ImportedAt: status.At, ContentDigest: receipt.ContentDigest, People: incoming}
	row.CompletedParts = 0
	for _, part := range row.Parts {
		if part.ImportedAt > 0 {
			row.CompletedParts++
		}
	}
	status.ExportArchiveKey = receipt.CollectionKey
	status.ExportIssue, status.ExportDetail = "", ""
	row.State = "partial"
	status.ExportState = FileExportWaiting
	if row.CompletedParts == row.PartCount {
		row.State = "complete"
		row.ImportedAt = status.At
		row.People = status.People
		status.ExportState = FileExportComplete
		status.ExportArchiveKey = ""
	}
	return saveArchiveHistory(ctx, tx, id, row)
}

// SetMetaArchivePartIssue preserves a resumable failure without creating a success receipt.
func (s *Store) SetMetaArchivePartIssue(ctx context.Context, owner, key, manifest string, count, index int, issue string) error {
	switch issue {
	case "ranges", "instagram_archive_html", "instagram_archive_sign_in", "download", "unavailable", "sign_in", "archive", "collection", "link_origin":
	default:
		return errors.New("Invalid provider archive part issue")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	row, err := metaCollectionRow(ctx, tx, FileImportAccountID(owner), &MetaArchiveReceipt{CollectionKey: key, ManifestDigest: manifest, PartCount: count, PartIndex: index})
	if err != nil {
		return err
	}
	part := &row.Parts[index-1]
	if part.ImportedAt == 0 {
		part.State = issue
		row.State = "partial"
		if err = saveArchiveHistory(ctx, tx, FileImportAccountID(owner), row); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// supersedeUnverifiedCollections marks the account's other failed collections without a verified
// part as superseded. They keep their part evidence in history but no longer count as partial,
// so a new selection leaves no stuck collection behind. Any verified part keeps its collection
// resumable, and placeholders whose parts are all pending stay hidden and unchanged.
func supersedeUnverifiedCollections(ctx context.Context, tx *sql.Tx, id, keep string) error {
	_, err := tx.ExecContext(ctx, `UPDATE most_source_state SET value=json_set(value,'$.state','superseded')
		WHERE account_id=? AND key GLOB ? AND key<>?
		  AND COALESCE(json_extract(value,'$.manifest_digest'),'')!=''
		  AND COALESCE(json_extract(value,'$.operation_binding'),'')=''
		  AND COALESCE(json_extract(value,'$.state'),'') IN ('ready','partial')
		  AND COALESCE(json_extract(value,'$.completed_parts'),0)=0
		  AND COALESCE(json_extract(value,'$.imported_at'),0)=0
		  AND NOT EXISTS (SELECT 1 FROM json_each(most_source_state.value,'$.parts') part
		    WHERE COALESCE(json_extract(part.value,'$.imported_at'),0)!=0
		       OR COALESCE(json_extract(part.value,'$.content_digest'),'')!='')
		  AND EXISTS (SELECT 1 FROM json_each(most_source_state.value,'$.parts') part
		    WHERE COALESCE(json_extract(part.value,'$.state'),'pending')!='pending')`,
		id, fileArchiveHistoryPrefix+"*", fileArchiveHistoryPrefix+keep)
	return err
}
