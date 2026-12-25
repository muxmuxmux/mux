package api

import (
	"os"
	"path/filepath"
	"testing"

	"most/core/localmx"
)

func TestCopyIntoBlobsLeavesNoStagedFileBehind(t *testing.T) {
	blobs, err := localmx.NewBlobs(filepath.Join(t.TempDir(), "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	c := &Core{blobs: blobs}
	data := []byte("fixture attachment bytes")
	source := filepath.Join(t.TempDir(), "picked.bin")
	if err = os.WriteFile(source, data, 0o600); err != nil {
		t.Fatal(err)
	}
	staged := func() int {
		t.Helper()
		entries, err := os.ReadDir(filepath.Join(blobs.Dir, "tmp"))
		if err != nil {
			t.Fatal(err)
		}
		return len(entries)
	}

	// A plain file where the blob's folder belongs makes the store refuse the staged copy.
	hash := localmx.BlobContentHash(data)
	blocker := filepath.Join(blobs.Dir, hash[:2])
	if err = os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = c.copyIntoBlobs(source); err == nil {
		t.Fatal("a blob was stored under a plain file")
	}
	if n := staged(); n != 0 {
		t.Fatalf("a refused copy left %d staged files", n)
	}

	if err = os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	got, err := c.copyIntoBlobs(source)
	if err != nil || got != hash {
		t.Fatalf("copy = %q, %v; want %q", got, err, hash)
	}
	if stored, err := os.ReadFile(filepath.Join(blobs.Dir, hash[:2], hash)); err != nil || string(stored) != string(data) {
		t.Fatalf("stored blob = %q, %v", stored, err)
	}
	if _, err = os.Stat(source); err != nil {
		t.Fatalf("the app's own copy was touched: %v", err)
	}
	if n := staged(); n != 0 {
		t.Fatalf("a stored copy left %d staged files", n)
	}
}
