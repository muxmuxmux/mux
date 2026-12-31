package store

import (
	"strings"
	"testing"
)

func TestMetaCollectionPersistsPartialDeduplicatesAndCompletesOnlyAllParts(t *testing.T) {
	ctx := t.Context()
	s := openTest(t)
	owner := "messenger:collection-fixture"
	if err := s.UpsertAccount(ctx, &Account{ID: owner, Network: "messenger", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcceptFileExport(ctx, owner); err != nil {
		t.Fatal(err)
	}
	entry := func(id string) DirectoryEntry {
		return DirectoryEntry{Network: FacebookExportNetwork, NativeID: id, Name: "Alice Example", Relation: "friend"}
	}
	if _, err := s.MergeMetaFileImport(ctx, owner, []DirectoryEntry{entry("old-fixture")}); err != nil {
		t.Fatal(err)
	}
	key, manifest := strings.Repeat("a", 64), strings.Repeat("b", 64)
	collection, err := s.MetaArchiveCollection(ctx, owner, key, manifest, 2)
	if err != nil || collection.State != "partial" || collection.ImportedAt != 0 || len(collection.Parts) != 2 {
		t.Fatalf("begin: %+v %v", collection, err)
	}
	status, err := s.FileImportStatus(ctx, FileImportAccountID(owner))
	if err != nil || status.ExportState != FileExportWaiting || status.People != 1 {
		t.Fatalf("begin status: %+v %v", status, err)
	}
	receipt := MetaArchiveReceipt{CollectionKey: key, ManifestDigest: manifest, PartIndex: 1, PartCount: 2, ContentDigest: strings.Repeat("c", 64)}
	status, changed, err := s.ApplyReadyMetaArchive(ctx, owner, []DirectoryEntry{entry("new-fixture")}, receipt, true)
	if err != nil || !changed || status.People != 2 || status.ExportState != FileExportWaiting || status.ExportArchiveKey != key {
		t.Fatalf("first: %+v %v %v", status, changed, err)
	}
	collection, err = s.MetaArchiveCollection(ctx, owner, key, manifest, 2)
	if err != nil || collection.ImportedAt != 0 || collection.CompletedParts != 1 || collection.Parts[0].State != "imported" {
		t.Fatalf("partial: %+v %v", collection, err)
	}
	replay, changed, err := s.ApplyReadyMetaArchive(ctx, owner, []DirectoryEntry{entry("new-fixture")}, receipt, true)
	if err != nil || changed || replay != status {
		t.Fatalf("duplicate: %+v %v %v", replay, changed, err)
	}
	receipt.ContentDigest = strings.Repeat("d", 64)
	if _, _, err = s.ApplyReadyMetaArchive(ctx, owner, []DirectoryEntry{entry("replacement-fixture")}, receipt, true); err == nil {
		t.Fatal("accepted changed part contents")
	}
	if _, err = s.MetaArchiveCollection(ctx, owner, key, strings.Repeat("e", 64), 2); err == nil {
		t.Fatal("accepted changed file list")
	}
	receipt.PartIndex, receipt.ContentDigest = 2, strings.Repeat("c", 64)
	if _, _, err = s.ApplyReadyMetaArchive(ctx, owner, []DirectoryEntry{}, receipt, true); err == nil {
		t.Fatal("duplicate callback assigned the same contents to another part")
	}
	receipt.PartIndex, receipt.ContentDigest = 2, strings.Repeat("f", 64)
	// A valid media-only ZIP uses a non-nil empty parsed list. It must retain earlier people.
	status, _, err = s.ApplyReadyMetaArchive(ctx, owner, []DirectoryEntry{}, receipt, true)
	if err != nil || status.People != 2 || status.ExportState != FileExportComplete {
		t.Fatalf("empty final part: %+v %v", status, err)
	}
	collection, err = s.MetaArchiveCollection(ctx, owner, key, manifest, 2)
	if err != nil || collection.CompletedParts != 2 || collection.ImportedAt == 0 || collection.State != "complete" || collection.Parts[1].State != "checked" {
		t.Fatalf("complete: %+v %v", collection, err)
	}
	rows, err := s.FileArchiveHistory(ctx, owner)
	if err != nil || len(rows) != 1 || rows[0].CompletedParts != 2 {
		t.Fatalf("durable history: %+v %v", rows, err)
	}
}

func TestMetaCollectionRejectsUnacceptedUnknownAndUnboundParts(t *testing.T) {
	ctx := t.Context()
	s := openTest(t)
	owner := "instagram:collection-fixture"
	if err := s.UpsertAccount(ctx, &Account{ID: owner, Network: "instagram", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	key, manifest := strings.Repeat("a", 64), strings.Repeat("b", 64)
	if _, err := s.MetaArchiveCollection(ctx, owner, key, manifest, 2); err == nil {
		t.Fatal("collection without accepted setup")
	}
	if _, err := s.AcceptFileExport(ctx, owner); err != nil {
		t.Fatal(err)
	}
	receipt := MetaArchiveReceipt{CollectionKey: key, ManifestDigest: manifest, PartIndex: 1, PartCount: 2, ContentDigest: strings.Repeat("c", 64)}
	if _, _, err := s.ApplyReadyMetaArchive(ctx, owner, []DirectoryEntry{}, receipt, true); err == nil {
		t.Fatal("unbound part created collection")
	}
	if _, err := s.MetaArchiveCollection(ctx, owner, key, manifest, 2); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ApplyReadyMetaArchive(ctx, owner, []DirectoryEntry{}, receipt, false); err == nil {
		t.Fatal("replacement permitted for partial collection")
	}
	receipt.PartIndex = 3
	if _, _, err := s.ApplyReadyMetaArchive(ctx, owner, []DirectoryEntry{}, receipt, true); err == nil {
		t.Fatal("out of range part")
	}
	receipt.PartIndex = 1
	receipt.PartCount = 3
	if _, _, err := s.ApplyReadyMetaArchive(ctx, owner, []DirectoryEntry{}, receipt, true); err == nil {
		t.Fatal("changed count")
	}
	row, err := s.InspectMetaArchiveCollection(ctx, owner, key, manifest, 2)
	if err != nil || row.CompletedParts != 0 || row.ImportedAt != 0 || len(row.Parts) != 2 {
		t.Fatalf("failed part recorded receipt: %+v %v", row, err)
	}
	rows, err := s.FileArchiveHistory(ctx, owner)
	if err != nil || len(rows) != 0 {
		t.Fatalf("unattempted collection became public import history: %+v %v", rows, err)
	}
}

func TestMetaCollectionProviderObservationKeepsImportState(t *testing.T) {
	ctx := t.Context()
	s := openTest(t)
	owner := "messenger:provider-observation-fixture"
	if err := s.UpsertAccount(ctx, &Account{ID: owner, Network: "messenger", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcceptFileExport(ctx, owner); err != nil {
		t.Fatal(err)
	}
	key, manifest := strings.Repeat("a", 64), strings.Repeat("b", 64)
	if _, err := s.MetaArchiveCollection(ctx, owner, key, manifest, 2); err != nil {
		t.Fatal(err)
	}
	observation := FileArchiveHistory{Key: key, State: "ready", Requested: "2026-01-02"}
	if err := s.ObserveFileArchive(ctx, owner, observation); err != nil {
		t.Fatal(err)
	}
	// The runner reads this exact collection before making its first network request.
	row, err := s.InspectMetaArchiveCollection(ctx, owner, key, manifest, 2)
	if err != nil || row.State != "partial" || row.CompletedParts != 0 || row.Requested != observation.Requested {
		t.Fatalf("pending parts after provider ready observation: %+v %v", row, err)
	}
	receipt := MetaArchiveReceipt{CollectionKey: key, ManifestDigest: manifest, PartIndex: 1, PartCount: 2, ContentDigest: strings.Repeat("c", 64)}
	observeResult := make(chan error, 1)
	go func() { observeResult <- s.ObserveFileArchive(ctx, owner, observation) }()
	_, _, importErr := s.ApplyReadyMetaArchive(ctx, owner, []DirectoryEntry{}, receipt, true)
	if observeErr := <-observeResult; importErr != nil || observeErr != nil {
		t.Fatalf("concurrent observation and import: %v %v", observeErr, importErr)
	}
	row, err = s.InspectMetaArchiveCollection(ctx, owner, key, manifest, 2)
	if err != nil || row.State != "partial" || row.CompletedParts != 1 ||
		row.Parts[0].ContentDigest != receipt.ContentDigest || row.Parts[1].State != "pending" {
		t.Fatalf("one part after overlapping observation: %+v %v", row, err)
	}
	receipt.PartIndex, receipt.ContentDigest = 2, strings.Repeat("d", 64)
	if _, _, err = s.ApplyReadyMetaArchive(ctx, owner, []DirectoryEntry{}, receipt, true); err != nil {
		t.Fatal(err)
	}
	observation.State, observation.Expires = "unavailable", "2026-01-03"
	if err = s.ObserveFileArchive(ctx, owner, observation); err != nil {
		t.Fatal(err)
	}
	row, err = s.InspectMetaArchiveCollection(ctx, owner, key, manifest, 2)
	if err != nil || row.State != "complete" || row.CompletedParts != 2 ||
		row.Expires != observation.Expires || row.Parts[1].ContentDigest != receipt.ContentDigest {
		t.Fatalf("completed collection after availability observation: %+v %v", row, err)
	}
}

func TestMetaCollectionRecoversExactLegacyReadyRow(t *testing.T) {
	ctx := t.Context()
	s := openTest(t)
	owner := "messenger:legacy-ready-fixture"
	if err := s.UpsertAccount(ctx, &Account{ID: owner, Network: "messenger", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcceptFileExport(ctx, owner); err != nil {
		t.Fatal(err)
	}
	key, manifest := strings.Repeat("a", 64), strings.Repeat("b", 64)
	if _, err := s.MetaArchiveCollection(ctx, owner, key, manifest, 2); err != nil {
		t.Fatal(err)
	}
	id := FileImportAccountID(owner)
	markObserved := func() {
		t.Helper()
		if _, err := s.DB.ExecContext(ctx, "UPDATE most_source_state SET value=json_set(value,'$.state','ready') WHERE account_id=? AND key=?",
			id, fileArchiveHistoryPrefix+key); err != nil {
			t.Fatal(err)
		}
	}
	markObserved()
	row, err := s.InspectMetaArchiveCollection(ctx, owner, key, manifest, 2)
	if err != nil || row.State != "partial" || row.CompletedParts != 0 {
		t.Fatalf("legacy zero-receipt collection: %+v %v", row, err)
	}
	raw, err := archiveHistoryRow(ctx, s.queryer(), id, key)
	if err != nil || raw.State != "ready" {
		t.Fatalf("inspection wrote to history: %+v %v", raw, err)
	}
	receipt := MetaArchiveReceipt{CollectionKey: key, ManifestDigest: manifest, PartIndex: 1, PartCount: 2, ContentDigest: strings.Repeat("c", 64)}
	if _, _, err = s.ApplyReadyMetaArchive(ctx, owner, []DirectoryEntry{}, receipt, true); err != nil {
		t.Fatal(err)
	}
	markObserved()
	if _, err = s.InspectMetaArchiveCollection(ctx, owner, key, strings.Repeat("d", 64), 2); err != ErrMetaArchiveCollection {
		t.Fatalf("changed manifest was admitted: %v", err)
	}
	row, found, err := s.LookupMetaArchiveCollection(ctx, owner, key, manifest, 2)
	if err != nil || !found || row.State != "partial" || row.CompletedParts != 1 ||
		row.Parts[0].ContentDigest != receipt.ContentDigest || row.Parts[1].State != "pending" {
		t.Fatalf("legacy partial lookup: %+v %v %v", row, found, err)
	}
	receipt.PartIndex, receipt.ContentDigest = 2, strings.Repeat("e", 64)
	if _, _, err = s.ApplyReadyMetaArchive(ctx, owner, []DirectoryEntry{}, receipt, true); err != nil {
		t.Fatal(err)
	}
	markObserved()
	row, err = s.MetaArchiveCollection(ctx, owner, key, manifest, 2)
	if err != nil || row.State != "complete" || row.CompletedParts != 2 || row.ImportedAt == 0 {
		t.Fatalf("legacy completed collection: %+v %v", row, err)
	}
	raw, err = archiveHistoryRow(ctx, s.queryer(), id, key)
	if err != nil || raw.State != "complete" || raw.Parts[1].ContentDigest != receipt.ContentDigest {
		t.Fatalf("exact reopening did not preserve completed receipt: %+v %v", raw, err)
	}
	markObserved()
	if _, err = s.DB.ExecContext(ctx, "UPDATE most_source_state SET value=json_set(value,'$.parts[1].content_digest','bad') WHERE account_id=? AND key=?",
		id, fileArchiveHistoryPrefix+key); err != nil {
		t.Fatal(err)
	}
	if _, err = s.InspectMetaArchiveCollection(ctx, owner, key, manifest, 2); err != ErrMetaArchiveCollection {
		t.Fatalf("malformed receipt was promoted to complete: %v", err)
	}
}

// A setup that was accepted but cannot be read reports the read error: asking the user to accept it
// again would not help.
func TestMetaCollectionReportsUnreadableSetup(t *testing.T) {
	ctx := t.Context()
	s := openTest(t)
	owner := "messenger:unreadable-setup-fixture"
	if err := s.UpsertAccount(ctx, &Account{ID: owner, Network: "messenger", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	const unset = "Accept this export setup first"
	key, manifest := strings.Repeat("a", 64), strings.Repeat("b", 64)
	if _, err := s.MetaArchiveCollection(ctx, owner, key, manifest, 2); err == nil || err.Error() != unset {
		t.Fatalf("without a setup: %v", err)
	}
	if _, err := s.AcceptFileExport(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, "UPDATE most_source_state SET value='{' WHERE account_id=? AND key='file_import'",
		FileImportAccountID(owner)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MetaArchiveCollection(ctx, owner, key, manifest, 2); err == nil || err.Error() == unset {
		t.Fatalf("unreadable setup: %v", err)
	}
}
