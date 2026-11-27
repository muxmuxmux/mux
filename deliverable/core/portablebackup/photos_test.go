package portablebackup

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"most/core/store"
)

func TestPhotoSnapshotReadsWALAndDropsDeviceLocalState(t *testing.T) {
	live := t.TempDir()
	dbName := filepath.Join(live, "most.db")
	db, err := sql.Open("sqlite3", sqliteURI(dbName, url.Values{
		"_journal_mode": {"WAL"}, "_foreign_keys": {"1"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = store.New(db).Upgrade(t.Context()); err != nil {
		t.Fatal(err)
	}

	blob := []byte("synthetic face crop")
	sum := sha256.Sum256(blob)
	digest := hex.EncodeToString(sum[:])
	blobs := filepath.Join(live, "blobs")
	if err = os.MkdirAll(filepath.Join(blobs, digest[:2]), 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(blobs, digest[:2], digest), blob, 0o600); err != nil {
		t.Fatal(err)
	}

	_, err = db.ExecContext(t.Context(), `
		INSERT INTO most_gphotos_photo (id, photo_key, title, taken_ts, local_id, local_uri, updated_ts)
			VALUES (1, 'sample', 'photo.jpg', 10, 'old-device-id', 'content://media/old', 10);
		INSERT INTO most_gphotos_tag (photo_id, name_key) VALUES (1, 'alice');
		INSERT INTO most_gphotos_part (id, name, origin, state, error, updated_ts)
			VALUES (1, 'finished.zip', 'file', 'done', '', 10),
			       (2, 'pending.zip', 'download', 'queued', 'private', 11);
		INSERT INTO most_gphotos_takeout (export_id, handed_ts, expires_ts) VALUES ('old-download', 10, 20);
		INSERT INTO most_gphotos_resume (part_id, resume_offset) VALUES (2, 500);
		INSERT INTO most_device_photo (media_id, uri, taken_ts, scanned_ts) VALUES ('old', 'content://media/old', 10, 10);
		INSERT INTO most_identity (id, network, native_id, display_name, avatar, extra)
			VALUES (10, 'gphotos', 'alice', 'Alice', ?, '{"face_photo":1,"other":"omit"}');
		INSERT INTO most_person (id, display_name) VALUES (20, 'Alice');
		INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (20, 10, 'user');
		CREATE TABLE connector_session (secret TEXT);
		INSERT INTO connector_session (secret) VALUES ('synthetic-secret');
	`, localBlobPrefix+digest)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(dbName + "-wal"); err != nil || info.Size() == 0 {
		t.Fatalf("fixture didn't produce a WAL: %v", err)
	}

	if err = os.WriteFile(filepath.Join(live, "settings.json"), []byte(`{"telegram":{"api_hash":"synthetic-credential"},"device_name":"old-device","incognito":true,"receipt_mode":"never"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	dir, m, err := stagePhotoSnapshot(t.Context(), dbName, blobs, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := validatePhotoStage(t.Context(), dir, m); err != nil {
		t.Fatalf("validate photo stage: %v", err)
	}
	badVersion := m
	badVersion.Schema++
	if err := validatePhotoStage(t.Context(), dir, badVersion); !errors.Is(err, errInvalid) {
		t.Fatalf("accepted wrong database version: %v", err)
	}
	if len(m.Files) != 3 {
		t.Fatalf("want database, preferences and referenced crop, got %d entries", len(m.Files))
	}
	prefs, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil || string(prefs) != `{"incognito":true,"receipt_mode":"never"}` {
		t.Fatalf("settings did not project to the allowed fields: %v", err)
	}
	staged, err := sql.Open("sqlite3", sqliteURI(filepath.Join(dir, "most.db"), url.Values{"mode": {"ro"}}))
	if err != nil {
		t.Fatal(err)
	}
	defer staged.Close()
	check := func(query string, want int) {
		t.Helper()
		var got int
		if err := staged.QueryRowContext(t.Context(), query).Scan(&got); err != nil || got != want {
			t.Fatalf("projection check: got %d, want %d, err %v", got, want, err)
		}
	}
	check(`SELECT count(*) FROM most_gphotos_photo WHERE local_id = '' AND local_uri = ''`, 1)
	check(`SELECT count(*) FROM most_gphotos_tag`, 1)
	check(`SELECT count(*) FROM most_gphotos_part WHERE state = 'done'`, 1)
	check(`SELECT count(*) FROM most_gphotos_part WHERE state <> 'done'`, 0)
	check(`SELECT count(*) FROM most_gphotos_takeout`, 0)
	check(`SELECT count(*) FROM most_gphotos_resume`, 0)
	check(`SELECT count(*) FROM most_device_photo`, 0)
	check(`SELECT count(*) FROM most_person_identity`, 1)
	check(`SELECT count(*) FROM most_identity WHERE extra = '{"face_photo":1}'`, 1)
	check(`SELECT count(*) FROM sqlite_schema WHERE name = 'connector_session'`, 0)
	crop, err := os.ReadFile(filepath.Join(dir, "blobs", digest[:2], digest))
	if err != nil || !bytes.Equal(crop, blob) {
		t.Fatalf("crop missing or invalid: %v", err)
	}
	code, err := GenerateRecoveryCode()
	if err != nil {
		t.Fatal(err)
	}
	var document bytes.Buffer
	exportParent := t.TempDir()
	written, err := WritePhotoDocument(t.Context(), &document, dbName, blobs, exportParent, code)
	if err != nil || written.FileCount != 3 {
		t.Fatalf("could not write photo document: %+v, %v", written, err)
	}
	if files, err := os.ReadDir(exportParent); err != nil || len(files) != 0 {
		t.Fatalf("plaintext export staging survived: %v", err)
	}
	parent := t.TempDir()
	token, read, err := StagePhotoDocument(t.Context(), &document, parent, code, written.FileBytes)
	if err != nil || read != written {
		t.Fatalf("could not stage photo document: %+v, %v", read, err)
	}
	marked, err := hasGeneration(filepath.Join(parent, token), token)
	if err != nil || !marked {
		t.Fatalf("restore stage was not prepared: %v", err)
	}
}

func TestPhotoValidationRejectsExtraTablesAndQueueRows(t *testing.T) {
	ctx := t.Context()
	for _, mutation := range []string{
		"CREATE TABLE connector_session (secret TEXT)",
		"INSERT INTO most_gphotos_takeout (export_id, handed_ts, expires_ts) VALUES ('pending', 1, 2)",
	} {
		dir := t.TempDir()
		db, err := sql.Open("sqlite3", filepath.Join(dir, "most.db"))
		if err != nil {
			t.Fatal(err)
		}
		if err = store.New(db).Upgrade(ctx); err != nil {
			db.Close()
			t.Fatal(err)
		}
		var m manifest
		if err = db.QueryRow("SELECT version FROM most_version").Scan(&m.Schema); err != nil {
			db.Close()
			t.Fatal(err)
		}
		_, err = db.Exec(mutation)
		db.Close()
		if err != nil {
			t.Fatal(err)
		}
		if err := validatePhotoStage(ctx, dir, m); !errors.Is(err, errInvalid) {
			t.Fatalf("accepted data outside photo scope: %v", err)
		}
	}
}

func TestOlderPhotoDocumentMigratesOffline(t *testing.T) {
	dir := t.TempDir()
	filename := filepath.Join(dir, "most.db")
	db, err := sql.Open("sqlite3", filename)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.New(db).Upgrade(t.Context()); err != nil {
		db.Close()
		t.Fatal(err)
	}
	_, err = db.Exec("DROP TABLE most_calendar_notice; UPDATE most_version SET version = 38")
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	file, err := fileEntry(t.Context(), filename, "most.db")
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	code, err := GenerateRecoveryCode()
	if err != nil {
		t.Fatal(err)
	}
	var document bytes.Buffer
	m := manifest{Version: formatVersion, Scope: photoScope, Schema: 38, Bytes: file.Bytes, Files: []entry{file}}
	if err = writeArchive(t.Context(), &document, root, m, code); err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	token, _, err := StagePhotoDocument(t.Context(), &document, parent, code, file.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(parent, liveName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("staging opened the live store")
	}
	staged, err := sql.Open("sqlite3", filepath.Join(parent, token, "most.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer staged.Close()
	var v int
	if err = staged.QueryRow("SELECT version FROM most_version").Scan(&v); err != nil || v != 39 {
		t.Fatalf("offline migration: version %d, error %v", v, err)
	}
}
