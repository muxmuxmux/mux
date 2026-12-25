//go:build android || darwin || linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestAnalyzerModelProvisionFixesIdentity(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "analyzer")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "model.gguf")
	model := []byte("GGUF fictional fixture, never parsed")
	hash := fmt.Sprintf("%x", sha256.Sum256(model))
	if _, err := openAnalyzerModel(root, hash, int64(len(model))); err == nil {
		t.Fatal("missing model accepted")
	}
	if err := os.WriteFile(path, model, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := openAnalyzerModel(root, hash, int64(len(model)))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	replacement := filepath.Join(dir, "replacement")
	if err := os.WriteFile(replacement, []byte("GGUF replacement bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	kept, err := io.ReadAll(f)
	if err != nil || string(kept) != string(model) {
		t.Fatal("verified descriptor was rebound")
	}
	deny := func(pin string, n int64) {
		t.Helper()
		if file, err := openAnalyzerModel(root, pin, n); err == nil {
			file.Close()
			t.Fatal("unverified model accepted")
		}
	}
	deny(hash, int64(len(model)))
	deny("", int64(len(model)))
	deny(hash, analyzerModelLimit+1)
	if err := os.WriteFile(replacement, model, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(replacement, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	deny(hash, int64(len(model)))
	if err := os.Rename(path, replacement); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(replacement, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(replacement, path); err != nil {
		t.Fatal(err)
	}
	deny(hash, int64(len(model)))
}

func TestAnalyzerNoApprovedArtifactDefaultsUnavailable(t *testing.T) {
	if _, ok := approvedAnalyzerModel(); ok || most_analyzer_model_descriptor() != nil || prepareAnalyzerLlama(nil, t.TempDir()) {
		t.Fatal("unprovisioned Analyzer reported available")
	}
}

func TestAnalyzerProvisionIsAtomicAndPinned(t *testing.T) {
	dir := t.TempDir()
	sourcePath := filepath.Join(t.TempDir(), "selected")
	data := []byte("GGUF explicit synthetic artifact")
	if err := os.WriteFile(sourcePath, data, 0600); err != nil {
		t.Fatal(err)
	}
	src, err := os.Open(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	pin := fmt.Sprintf("%x", sha256.Sum256(data))
	descriptor, ok := parseAnalyzerModelDescriptor(pin, fmt.Sprint(len(data)))
	if !ok {
		t.Fatal("valid synthetic descriptor rejected")
	}
	if err := installAnalyzerModelFD(dir, int(src.Fd()), descriptor); err != nil {
		t.Fatal(err)
	}
	if offset, err := src.Seek(0, io.SeekCurrent); err != nil || offset != 0 {
		t.Fatalf("native provisioning closed or repositioned the caller FD: %d %v", offset, err)
	}
	wrong := fmt.Sprintf("%064d", 0)
	if err := installAnalyzerModel(dir, src, wrong, int64(len(data))); err == nil {
		t.Fatal("bad replacement accepted")
	}
	f, err := openAnalyzerModel(dir, pin, int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	names, err := os.ReadDir(filepath.Join(dir, "analyzer"))
	if err != nil || len(names) != 1 || names[0].Name() != "model.gguf" {
		t.Fatalf("unexpected provision state: %v %v", names, err)
	}
}

func TestAnalyzerModelStreamKeepsExistingCacheOnCancellationOrWrongBytes(t *testing.T) {
	dir := t.TempDir()
	pinned := []byte("GGUF pinned fictional model")
	pin := fmt.Sprintf("%x", sha256.Sum256(pinned))
	if err := receiveAnalyzerModel(t.Context(), dir, bytes.NewReader(pinned), pin, int64(len(pinned))); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := receiveAnalyzerModel(ctx, dir, bytes.NewReader(pinned), pin, int64(len(pinned))); err == nil {
		t.Fatal("cancelled download accepted")
	}
	tooLong := append(bytes.Clone(pinned), '!')
	if err := receiveAnalyzerModel(t.Context(), dir, bytes.NewReader(tooLong), pin, int64(len(pinned))); err == nil {
		t.Fatal("oversized download accepted")
	}
	path := filepath.Join(dir, "analyzer")
	got, err := os.ReadFile(filepath.Join(path, "model.gguf"))
	if err != nil || !bytes.Equal(got, pinned) {
		t.Fatalf("previous cache changed: %v", err)
	}
	entries, err := os.ReadDir(path)
	if err != nil || len(entries) != 1 {
		t.Fatalf("partial model remained in cache: %v %v", entries, err)
	}
}

// sweepingReader sweeps the data directory in the middle of a download.
type sweepingReader struct {
	io.Reader
	dataDir string
}

func (r sweepingReader) Read(p []byte) (int, error) {
	sweepAnalyzerProvisions(r.dataDir)
	return r.Reader.Read(p)
}

func TestSweepRemovesOnlyModelsLeftByAStoppedProcess(t *testing.T) {
	dir := t.TempDir()
	sweepAnalyzerProvisions(dir) // no model was ever downloaded
	model := []byte("GGUF pinned fictional model")
	pin := fmt.Sprintf("%x", sha256.Sum256(model))
	path := filepath.Join(dir, "analyzer")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, analyzerProvisionPrefix+"00ff"), model[:9], 0o600); err != nil {
		t.Fatal(err)
	}
	// A download running meanwhile keeps its own file and completes.
	if err := receiveAnalyzerModel(t.Context(), dir, sweepingReader{bytes.NewReader(model), dir}, pin, int64(len(model))); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(path)
	if err != nil || len(entries) != 1 || entries[0].Name() != "model.gguf" {
		t.Fatalf("after the sweep: %v, %v", entries, err)
	}
}
