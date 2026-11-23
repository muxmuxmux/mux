package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// encryptedMagic starts every encrypted store file, so a format change can be told apart later.
const encryptedMagic = "most-secrets-v1\n"

// EncryptedFileStore keeps secrets in one file encrypted with AES-256-GCM. Its 32-byte key comes
// from the platform: on Android it is a random data key wrapped by a Keystore key, unwrapped by the
// app and handed over in memory (data-model.md, "Secrets").
type EncryptedFileStore struct {
	path string
	aead cipher.AEAD
	mu   sync.Mutex
}

// NewEncryptedFileStore uses path with key, which must be 32 bytes.
func NewEncryptedFileStore(path string, key []byte) (*EncryptedFileStore, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("secret store key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return &EncryptedFileStore{path: path, aead: aead}, nil
}

// ErrUnreadable means the file exists but cannot be decrypted with this key.
var ErrUnreadable = errors.New("secret store cannot be decrypted with this key")

func (f *EncryptedFileStore) load() (map[string]string, error) {
	data, err := os.ReadFile(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	} else if err != nil {
		return nil, err
	}
	ns := f.aead.NonceSize()
	if len(data) < len(encryptedMagic)+ns || string(data[:len(encryptedMagic)]) != encryptedMagic {
		return nil, ErrUnreadable
	}
	data = data[len(encryptedMagic):]
	plain, err := f.aead.Open(nil, data[:ns], data[ns:], []byte(encryptedMagic))
	if err != nil {
		return nil, ErrUnreadable
	}
	m := map[string]string{}
	if err = json.Unmarshal(plain, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func (f *EncryptedFileStore) save(m map[string]string) error {
	plain, err := json.Marshal(m)
	if err != nil {
		return err
	}
	nonce := make([]byte, f.aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return err
	}
	out := append([]byte(encryptedMagic), nonce...)
	out = f.aead.Seal(out, nonce, plain, []byte(encryptedMagic))
	tmp := f.path + ".tmp"
	if err = writeSynced(tmp, out); err != nil {
		return err
	}
	return os.Rename(tmp, f.path)
}

func writeSynced(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err = file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err = file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func (f *EncryptedFileStore) Get(key string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, err := f.load()
	if err != nil {
		return "", err
	}
	v, ok := m[key]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (f *EncryptedFileStore) Put(key, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, err := f.load()
	if err != nil {
		return err
	}
	m[key] = value
	return f.save(m)
}

func (f *EncryptedFileStore) Delete(key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, err := f.load()
	if err != nil {
		return err
	}
	if _, ok := m[key]; !ok {
		return nil
	}
	delete(m, key)
	return f.save(m)
}

// Open returns the secret store in dataDir. With a key it is the encrypted store (secrets.enc),
// into which a plaintext secrets.json is migrated first; without one it is the plaintext file
// store. notes receives what the migration did, for the log; it never carries secret values.
func Open(dataDir string, key []byte, notes func(msg string)) (Store, error) {
	if notes == nil {
		notes = func(string) {}
	}
	plainPath := filepath.Join(dataDir, "secrets.json")
	if len(key) == 0 {
		return NewFileStore(plainPath)
	}
	enc, err := NewEncryptedFileStore(filepath.Join(dataDir, "secrets.enc"), key)
	if err != nil {
		return nil, err
	}
	enc.mu.Lock()
	_, err = enc.load()
	enc.mu.Unlock()
	if errors.Is(err, ErrUnreadable) {
		// The key changed (for example the Keystore key is gone). Keep the old file aside rather
		// than overwriting it, and start empty.
		aside := enc.path + ".unreadable-" + time.Now().UTC().Format("20060102T150405")
		if rerr := os.Rename(enc.path, aside); rerr != nil {
			return nil, fmt.Errorf("secret store is unreadable and could not be moved aside: %w", rerr)
		}
		notes("The encrypted secret store could not be decrypted with this key; kept it as " + filepath.Base(aside) + " and started an empty one")
	} else if err != nil {
		return nil, err
	}
	if err = migratePlain(plainPath, enc); err != nil {
		// The plaintext file stays, so nothing is lost; the next start tries again.
		notes("Moving secrets.json into the encrypted store failed: " + err.Error())
		return nil, err
	}
	return enc, nil
}

// migratePlain copies every secret from the plaintext file into dst, reads each back, and only
// then deletes the plaintext file.
func migratePlain(plainPath string, dst Store) error {
	if _, err := os.Stat(plainPath); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	src, err := NewFileStore(plainPath)
	if err != nil {
		return err
	}
	src.mu.Lock()
	m, err := src.load()
	src.mu.Unlock()
	if err != nil {
		return err
	}
	if err = Move(dst, m); err != nil {
		return err
	}
	return os.Remove(plainPath)
}

// Move writes every value into dst and verifies each one reads back unchanged.
func Move(dst Store, values map[string]string) error {
	for k, v := range values {
		if err := dst.Put(k, v); err != nil {
			return fmt.Errorf("write %s: %w", k, err)
		}
	}
	for k, v := range values {
		got, err := dst.Get(k)
		if err != nil {
			return fmt.Errorf("read back %s: %w", k, err)
		} else if got != v {
			return fmt.Errorf("read back %s: value differs", k)
		}
	}
	return nil
}
