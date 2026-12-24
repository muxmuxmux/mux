package localmx

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"maunium.net/go/mautrix/bridgev2"
)

func TestBlobsPutRepairsTruncatedFile(t *testing.T) {
	blobs, err := NewBlobs(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	original := []byte("synthetic original video bytes")
	hash, err := blobs.Put(original)
	if err != nil {
		t.Fatal(err)
	}
	path := blobs.path(hash)
	if err := os.Truncate(path, 4); err != nil {
		t.Fatal(err)
	}
	repairedHash, err := blobs.Put(original)
	if err != nil || repairedHash != hash {
		t.Fatalf("Put after truncation returned %q, %v", repairedHash, err)
	}
	repaired, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(repaired, original) {
		t.Fatalf("repaired media = %q, error = %v", repaired, err)
	}
}

func TestStreamUploadLeavesNoScratchFileWhenStoringFails(t *testing.T) {
	c, _ := newTestConnector(t)
	data := []byte("synthetic streamed video bytes")
	// A regular file where the blob's directory belongs makes storing fail.
	if err := os.WriteFile(filepath.Join(c.Blobs.Dir, BlobContentHash(data)[:2]), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(t.TempDir(), "converted")
	for name, result := range map[string]*bridgev2.FileStreamResult{"scratch": {}, "replacement": {ReplacementFile: replacement}} {
		_, _, err := c.BotIntent().UploadMediaStream(context.Background(), "", int64(len(data)), true, func(w io.Writer) (*bridgev2.FileStreamResult, error) {
			if result.ReplacementFile != "" {
				return result, os.WriteFile(result.ReplacementFile, data, 0o600)
			}
			_, err := w.Write(data)
			return result, err
		})
		if err == nil {
			t.Fatalf("%s: stored a blob under a regular file", name)
		}
		if left, err := os.ReadDir(filepath.Join(c.Blobs.Dir, "tmp")); err != nil || len(left) != 0 {
			t.Fatalf("%s: scratch files left behind: %v, %v", name, left, err)
		}
	}
	if _, err := os.Stat(replacement); !os.IsNotExist(err) {
		t.Fatalf("the replacement file was left behind: %v", err)
	}
}

func TestOpeningBlobsRemovesScratchFilesLeftByAStoppedProcess(t *testing.T) {
	dir := t.TempDir()
	blobs, err := NewBlobs(dir)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := blobs.Put([]byte("synthetic stored photo bytes"))
	if err != nil {
		t.Fatal(err)
	}
	// A download that never finished: its scratch file outlived the process.
	scratch, err := blobs.TempFile()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = scratch.WriteString("half a download"); err != nil {
		t.Fatal(err)
	}
	if err = scratch.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := NewBlobs(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(scratch.Name()); !os.IsNotExist(err) {
		t.Fatalf("the scratch file survived a restart: %v", err)
	}
	if _, err = again.PathFor(again.URI(hash)); err != nil {
		t.Fatalf("a stored blob was lost: %v", err)
	}
	if next, err := again.TempFile(); err != nil {
		t.Fatalf("no scratch file after the sweep: %v", err)
	} else {
		next.Close()
		os.Remove(next.Name())
	}
}
