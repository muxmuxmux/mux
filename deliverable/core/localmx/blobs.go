package localmx

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"maunium.net/go/mautrix/id"
)

// Blobs is the content-addressed media directory (`blobs/` in data-model.md).
type Blobs struct {
	Dir string
}

func NewBlobs(dir string) (*Blobs, error) {
	if err := os.MkdirAll(filepath.Join(dir, "tmp"), 0o700); err != nil {
		return nil, err
	}
	return &Blobs{Dir: dir}, nil
}

func (b *Blobs) path(hash string) string {
	return filepath.Join(b.Dir, hash[:2], hash)
}

// Put stores data and returns its SHA-256 hex.
func (b *Blobs) Put(data []byte) (string, error) {
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	p := b.path(hash)
	if _, err := os.Stat(p); err == nil {
		return hash, nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Join(b.Dir, "tmp"), "put-*")
	if err != nil {
		return "", err
	}
	if _, err = tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return "", err
	}
	tmp.Close()
	return hash, os.Rename(tmp.Name(), p)
}

// TempFile returns a scratch file inside the blob directory, so a later rename stays on one filesystem.
func (b *Blobs) TempFile() (*os.File, error) {
	return os.CreateTemp(filepath.Join(b.Dir, "tmp"), "stream-*")
}

// PutFile moves an existing file into the store and returns its hash.
func (b *Blobs) PutFile(src string) (string, error) {
	f, err := os.Open(src)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	f.Close()
	if err != nil {
		return "", err
	}
	hash := hex.EncodeToString(h.Sum(nil))
	p := b.path(hash)
	if err = os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", err
	}
	if err = os.Rename(src, p); err != nil {
		// A replacement file may live on another filesystem; copy it instead.
		if err = copyFile(src, p); err != nil {
			return "", err
		}
		os.Remove(src)
	}
	return hash, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// URI is the mxc URI of a stored blob.
func (b *Blobs) URI(hash string) id.ContentURIString {
	return id.ContentURI{Homeserver: ServerName, FileID: hash}.CUString()
}

var ErrNotLocal = errors.New("media is not stored on this device")

// PathFor resolves an mxc URI to a local file path.
func (b *Blobs) PathFor(uri id.ContentURIString) (string, error) {
	parsed, err := uri.Parse()
	if err != nil {
		return "", err
	}
	if parsed.Homeserver != ServerName || len(parsed.FileID) != 64 || strings.ContainsAny(parsed.FileID, "./\\") {
		return "", fmt.Errorf("%w: %s", ErrNotLocal, uri)
	}
	p := b.path(parsed.FileID)
	if _, err = os.Stat(p); err != nil {
		return "", fmt.Errorf("%w: %s", ErrNotLocal, uri)
	}
	return p, nil
}
