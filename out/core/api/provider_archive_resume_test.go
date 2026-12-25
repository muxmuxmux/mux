package api

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"most/core/store"
)

func TestMetaArchiveDurableBindingAndSkip(t *testing.T) {
	c, _ := newBareCore(t)
	const owner, profileID = "messenger:resume-fixture", "100000000000001"
	profile := metaExportProfileDigest("messenger", profileID)
	for _, id := range []string{owner, "messenger:second-fixture"} {
		if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: id, Network: "messenger", LoginID: profileID, Kind: "chat"}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Store.AcceptFileExport(c.ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	b := metaArchiveBinding{owner, profile, strings.Repeat("a", 64), strings.Repeat("b", 64), 2}
	legacyKey := strings.Repeat("c", 64)
	if _, err := c.Store.MetaArchiveCollection(c.ctx, owner, legacyKey, b.ManifestDigest, 2); err != nil {
		t.Fatal(err)
	}
	legacyPart := store.MetaArchiveReceipt{Key: legacyKey, ContentDigest: strings.Repeat("d", 64), CollectionKey: legacyKey, ManifestDigest: b.ManifestDigest, PartIndex: 1, PartCount: 2}
	if _, _, err := c.Store.ApplyReadyMetaArchive(c.ctx, owner, []store.DirectoryEntry{}, legacyPart, true); err != nil {
		t.Fatal(err)
	}
	before, err := c.Store.FileArchiveHistory(c.ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	var result metaArchiveResolution
	if err := json.Unmarshal(call(t, c, "directory.archive_collection.resolve", b), &result); err != nil || result.Found {
		t.Fatalf("resolver adopted a legacy collection: %+v %v", result, err)
	}
	after, err := c.Store.FileArchiveHistory(c.ctx, owner)
	if err != nil || len(before) != len(after) {
		t.Fatal("resolve altered history")
	}
	if err := json.Unmarshal(call(t, c, "directory.archive_collection.bind", b), &result); err != nil || !result.Found || result.Collection == nil {
		t.Fatalf("binding not found: %+v %v", result, err)
	}
	key := result.Collection.Key
	if key == legacyKey || result.Collection.CompletedParts != 0 {
		t.Fatal("new operation inherited legacy progress")
	}
	f, err := os.CreateTemp(t.TempDir(), "fixture-zip")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err = f.Write(collectionTestZIP(t, "fixture.bin", true)); err != nil {
		t.Fatal(err)
	}
	p := providerArchiveRequest{AccountID: owner, Profile: profile, OperationKey: b.OperationKey,
		CollectionKey: key, ManifestDigest: b.ManifestDigest, PartCount: 2, PartIndex: 1, ArchiveFD: int(f.Fd()),
		InstagramDeliveryProfile: profile, URL: "https://bigzipfiles.facebook.com/fixture.zip"}
	got, err := c.importProviderArchive(p)
	if err != nil || got["completed_parts"] != "1" || got["part_state"] != "imported" {
		t.Fatalf("import: %v %v", got, err)
	}
	if err := json.Unmarshal(call(t, c, "directory.archive_collection.resolve", b), &result); err != nil || !result.Found ||
		result.Collection.Key != key || result.Collection.CompletedParts != 1 || result.Collection.Parts[1].State != "pending" {
		t.Fatalf("resume: %+v %v", result, err)
	}
	p.ArchiveFD = 999999 // If opened, this would fail. The exact receipt makes the read unnecessary.
	got, err = c.importProviderArchive(p)
	if err != nil || got["already_verified"] != "true" || got["completed_parts"] != "1" {
		t.Fatalf("replay: %v %v", got, err)
	}
	p.Profile, p.OperationKey = "", ""
	got, err = c.importProviderArchive(p)
	if err != nil || got["issue"] != "collection" {
		t.Fatalf("unbound replay: %v %v", got, err)
	}
	// A new verified index can complete the resumed collection while the old
	// index continues to resolve to its original receipt.
	second, err := os.CreateTemp(t.TempDir(), "fixture-second")
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if _, err = second.Write(collectionTestZIP(t, "different.bin", false)); err != nil {
		t.Fatal(err)
	}
	p.Profile, p.OperationKey = profile, b.OperationKey
	p.PartIndex, p.ArchiveFD = 2, int(second.Fd())
	got, err = c.importProviderArchive(p)
	if err != nil || got["collection_state"] != "complete" || got["completed_parts"] != "2" || got["part_state"] != "checked" {
		t.Fatalf("resume missing part: %v %v", got, err)
	}

	changed := b
	changed.ManifestDigest = strings.Repeat("e", 64)
	if _, err = c.resolveMetaArchiveBinding(changed, false); !errors.Is(err, store.ErrMetaArchiveCollection) {
		t.Fatalf("manifest change: %v", err)
	}
	for _, different := range []metaArchiveBinding{
		{"messenger:second-fixture", profile, b.OperationKey, b.ManifestDigest, 2},
		{owner, profile, strings.Repeat("f", 64), b.ManifestDigest, 2},
	} {
		row, err := c.resolveMetaArchiveBinding(different, false)
		if err != nil || row.Found {
			t.Fatalf("wrong owner or operation: %v %v", row, err)
		}
	}
	unproven := b
	unproven.OperationKey = strings.Repeat("1", 64)
	if _, err := c.Store.MetaArchiveCollection(c.ctx, owner, unproven.key(), b.ManifestDigest, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := c.resolveMetaArchiveBinding(unproven, true); !errors.Is(err, store.ErrMetaArchiveCollection) {
		t.Fatalf("legacy key without explicit binding: %v", err)
	}
}

func TestMetaArchivePartAdmission(t *testing.T) {
	var w metaArchiveWork
	one := metaArchivePartSlot{"account", "archive", 1}
	two := metaArchivePartSlot{"account", "archive", 2}
	three := metaArchivePartSlot{"account", "archive", 3}
	r1, ok := w.admit(one)
	if !ok {
		t.Fatal("first rejected")
	}
	defer r1()
	if _, ok := w.admit(one); ok {
		t.Fatal("duplicate admitted")
	}
	r2, ok := w.admit(two)
	if !ok {
		t.Fatal("second rejected")
	}
	defer r2()
	if _, ok := w.admit(three); ok {
		t.Fatal("third admitted")
	}
	r1()
	r3, ok := w.admit(three)
	if !ok {
		t.Fatal("released capacity not reusable")
	}
	defer r3()
}
