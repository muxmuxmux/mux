package localmx

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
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

// A file that cannot be renamed into the store is copied through the scratch directory, which a
// restart sweeps, so a process stopped during the copy leaves nothing beside the stored blobs.
func TestPutFileCopiesThroughTheScratchDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("directory permissions do not stop root from renaming")
	}
	blobs, err := NewBlobs(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("synthetic converted video bytes")
	bucket := filepath.Dir(blobs.path(BlobContentHash(data)))
	// A pipe in a read-only directory: the rename fails, and the copy waits for its writer.
	dir := t.TempDir()
	src := filepath.Join(dir, "converted")
	if err = unix.Mkfifo(src, 0o600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	done := make(chan error, 1)
	go func() {
		hash, err := blobs.PutFile(src)
		if err == nil && hash != BlobContentHash(data) {
			err = errors.New("stored under " + hash)
		}
		done <- err
	}()
	write := func(check func()) {
		w, err := os.OpenFile(src, os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer w.Close()
		check()
		if _, err = w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	write(func() {})
	// The bucket appears once the first read, for the hash, is over.
	waitFor(t, "the hash", func() bool { _, err := os.Stat(bucket); return err == nil })
	write(func() {
		if beside, err := os.ReadDir(bucket); err != nil || len(beside) != 0 {
			t.Errorf("a partial copy sits beside the stored blobs: %v, %v", beside, err)
		}
		if scratch, err := os.ReadDir(filepath.Join(blobs.Dir, "tmp")); err != nil || len(scratch) != 1 {
			t.Errorf("scratch files = %v, %v", scratch, err)
		}
	})
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(blobs.path(BlobContentHash(data)))
	if err != nil || !bytes.Equal(stored, data) {
		t.Fatalf("stored = %q, %v", stored, err)
	}
	if left, err := os.ReadDir(filepath.Join(blobs.Dir, "tmp")); err != nil || len(left) != 0 {
		t.Fatalf("scratch files left behind: %v, %v", left, err)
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
