package main

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"most/core/api"
	"most/core/portablebackup"
	"most/core/store"
)

func TestUnifiedBackupDescriptorReceiptAndStartupGate(t *testing.T) {
	parent := t.TempDir()
	live := filepath.Join(parent, "most")
	if err := os.Mkdir(live, 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", filepath.Join(live, "most.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err = store.New(db).Upgrade(t.Context()); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	core, coreDataDir = &api.Core{}, live
	t.Cleanup(func() { core, coreDataDir = nil, "" })

	path := filepath.Join(t.TempDir(), "synthetic-backup")
	output, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	encrypted := true
	result, err := runBackup(backupRequest{Method: "unified.write", Parent: parent, FD: int(output.Fd()), Encrypted: &encrypted})
	closeErr := output.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("write: %v, close: %v", err, closeErr)
	}
	receipt := result.(unifiedReceipt)

	read := func(request backupRequest) (any, error) {
		t.Helper()
		input, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer input.Close()
		request.FD = int(input.Fd())
		return runBackup(request)
	}
	if _, err = read(backupRequest{Method: "unified.verify", Parent: parent}); !errors.Is(err, portablebackup.ErrUnifiedCodeRequired) {
		t.Fatalf("expected a code prompt, got %v", err)
	}
	result, err = read(backupRequest{Method: "unified.verify", Parent: parent, Code: receipt.RecoveryCode})
	if err != nil {
		t.Fatal(err)
	}
	verified := result.(unifiedReceipt)
	if verified.Bytes <= 0 || verified.Bytes != receipt.Bytes || verified.Digest != receipt.Digest ||
		!reflect.DeepEqual(verified.Manifest, receipt.Manifest) || verified.RecoveryCode != "" {
		t.Fatal("reopened document differs from the write receipt")
	}

	target := t.TempDir()
	result, err = read(backupRequest{Method: "unified.prepare", Parent: target, Code: receipt.RecoveryCode, Digest: verified.Digest, Bytes: verified.Bytes, Encrypted: &verified.Manifest.Encrypted})
	if err != nil {
		t.Fatal(err)
	}
	prepared := result.(portablebackup.UnifiedRestore)
	activate := backupRequest{Method: "unified.activate", Parent: target, Token: prepared.Token}
	if _, err = runBackup(activate); !errors.Is(err, os.ErrExist) {
		t.Fatalf("startup gate: %v", err)
	}
	core, coreDataDir = nil, ""
	if _, err = runBackup(activate); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(target, "most", "portable-recovery", "storage.sqlite")); err != nil {
		t.Fatal(err)
	}
}
