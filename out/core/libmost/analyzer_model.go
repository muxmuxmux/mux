//go:build android || darwin || linux

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"golang.org/x/sys/unix"
)

var errAnalyzerModelFileUnavailable = errors.New("Analyzer model file unavailable")

// openAnalyzerModel returns the same descriptor it verified. The private provisioner replaces
// files atomically and never modifies a model in place.
func openAnalyzerModel(dataDir, sha string, size int64) (*os.File, error) {
	return openAnalyzerModelContext(context.Background(), dataDir, sha, size)
}

func openAnalyzerModelContext(ctx context.Context, dataDir, sha string, size int64) (*os.File, error) {
	expected, err := hex.DecodeString(sha)
	if err != nil || len(expected) != sha256.Size || !(analyzerModelDescriptor{SHA256: sha, SizeBytes: size}).sizeAllowed(runtime.GOOS) {
		return nil, errors.New("no approved Analyzer model")
	}
	f, err := openAnalyzerModelCandidate(dataDir, size)
	if err != nil {
		return nil, err
	}
	fail := func() (*os.File, error) { f.Close(); return nil, errors.New("Analyzer model failed verification") }
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil || string(magic[:]) != "GGUF" {
		return fail()
	}
	digest := sha256.New()
	_, _ = digest.Write(magic[:])
	n, err := io.Copy(digest, io.LimitReader(analyzerModelReader{ctx, f}, size-3))
	if err != nil || n != size-4 || subtle.ConstantTimeCompare(digest.Sum(nil), expected) != 1 {
		return fail()
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return fail()
	}
	return f, nil
}

func openAnalyzerModelCandidate(dataDir string, size int64) (*os.File, error) {
	dir, err := unix.Open(filepath.Join(dataDir, "analyzer"), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errAnalyzerModelFileUnavailable
	}
	defer unix.Close(dir)
	fd, err := unix.Openat(dir, "model.gguf", unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errAnalyzerModelFileUnavailable
	}
	f := os.NewFile(uintptr(fd), "analyzer model")
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != size || info.Mode().Perm()&0o077 != 0 {
		f.Close()
		return nil, errors.New("Analyzer model failed verification")
	}
	return f, nil
}

type analyzerModelReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r analyzerModelReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

// installAnalyzerModel copies one explicitly selected file into app-private storage. The
// approved hash and length come from the build, never from a picker or the file itself.
// installAnalyzerModelFD keeps the selected descriptor owned by the native caller.
func installAnalyzerModelFD(dataDir string, fd int, model analyzerModelDescriptor) error {
	if fd < 0 {
		return errors.New("no selected Analyzer file descriptor")
	}
	copyFD, err := unix.FcntlInt(uintptr(fd), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(copyFD), "selected Analyzer model")
	defer file.Close()
	return installAnalyzerModel(dataDir, file, model.SHA256, model.SizeBytes)
}

func installAnalyzerModel(dataDir string, source *os.File, sha string, size int64) error {
	info, err := source.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return errors.New("selected Analyzer model has the wrong size")
	}
	return receiveAnalyzerModel(context.Background(), dataDir, io.NewSectionReader(source, 0, size+1), sha, size)
}

// analyzerProvisionPrefix names the temporary file a model is received into.
const analyzerProvisionPrefix = ".provision-"

// analyzerProvisions holds the names of the temporary files this process is writing.
var analyzerProvisions sync.Map

// sweepAnalyzerProvisions removes the partial models, over a gigabyte each, that a process stopped
// during a download or a copy left behind. The caller's Core holds the data directory, so any file
// this process is not writing has no writer.
func sweepAnalyzerProvisions(dataDir string) {
	fd, err := unix.Open(filepath.Join(dataDir, "analyzer"), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return
	}
	dir := os.NewFile(uintptr(fd), "analyzer directory")
	defer dir.Close()
	names, _ := dir.Readdirnames(-1)
	for _, name := range names {
		if _, writing := analyzerProvisions.Load(name); !writing && strings.HasPrefix(name, analyzerProvisionPrefix) {
			_ = unix.Unlinkat(fd, name, 0)
		}
	}
}

func receiveAnalyzerModel(ctx context.Context, dataDir string, source io.Reader, sha string, size int64) error {
	expected, err := hex.DecodeString(sha)
	if err != nil || len(expected) != sha256.Size || !(analyzerModelDescriptor{SHA256: sha, SizeBytes: size}).sizeAllowed(runtime.GOOS) {
		return errors.New("no approved Analyzer model")
	}
	source = analyzerModelReader{ctx, source}
	var prefix [4]byte
	if _, err := io.ReadFull(source, prefix[:]); err != nil || string(prefix[:]) != "GGUF" {
		return errors.New("selected Analyzer model is not a GGUF")
	}
	path := filepath.Join(dataDir, "analyzer")
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	dir, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(dir)
	var st unix.Stat_t
	if err := unix.Fstat(dir, &st); err != nil || st.Uid != uint32(os.Getuid()) || st.Mode&0077 != 0 {
		return errors.New("Analyzer directory is not private")
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	name := analyzerProvisionPrefix + hex.EncodeToString(nonce[:])
	analyzerProvisions.Store(name, true)
	defer analyzerProvisions.Delete(name)
	fd, err := unix.Openat(dir, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	out := os.NewFile(uintptr(fd), "temporary Analyzer model")
	defer out.Close()
	defer unix.Unlinkat(dir, name, 0)
	digest := sha256.New()
	writer := io.MultiWriter(out, digest)
	if _, err := writer.Write(prefix[:]); err != nil {
		return err
	}
	n, err := io.Copy(writer, io.LimitReader(source, size-3))
	if err != nil {
		return err
	}
	if n != size-4 || subtle.ConstantTimeCompare(digest.Sum(nil), expected) != 1 {
		return errors.New("selected Analyzer model did not match the approved hash")
	}
	if err := out.Sync(); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return unix.Renameat(dir, name, dir, "model.gguf")
}
