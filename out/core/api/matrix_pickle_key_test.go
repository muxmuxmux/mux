package api

import (
	"bytes"
	"encoding/base64"
	"errors"
	"testing"

	"most/core/secrets"
)

// matrixPickleUnreadableSecrets is a secret store whose reads fail for a reason other than a
// missing entry.
type matrixPickleUnreadableSecrets struct {
	*secrets.Memory
}

func (matrixPickleUnreadableSecrets) Get(string) (string, error) {
	return "", errors.New("the secret store is locked")
}

func TestMatrixPickleKeyIsMadeOnceAndNeverReplaced(t *testing.T) {
	c := &Core{}
	if _, err := c.matrixPickleKey(); err == nil {
		t.Fatal("a key was made without a secret store")
	}

	store := secrets.NewMemory()
	c.secrets = store
	first, err := c.matrixPickleKey()
	if err != nil || len(first) != 32 {
		t.Fatalf("first key = %d bytes, %v", len(first), err)
	}
	saved, err := store.Get(matrixPickleKeyName)
	if err != nil {
		t.Fatal(err)
	}
	if decoded, err := base64.StdEncoding.DecodeString(saved); err != nil || !bytes.Equal(decoded, first) {
		t.Fatalf("the saved key does not match the returned one: %v", err)
	}
	again, err := c.matrixPickleKey()
	if err != nil || !bytes.Equal(again, first) {
		t.Fatalf("the second read made another key: %v", err)
	}

	// A damaged entry is reported and kept: a new key could not open the existing crypto store.
	for _, damaged := range []string{"", "not base64!", base64.StdEncoding.EncodeToString(first[:16])} {
		if err = store.Put(matrixPickleKeyName, damaged); err != nil {
			t.Fatal(err)
		}
		if key, err := c.matrixPickleKey(); err == nil {
			t.Fatalf("damaged entry %q returned a %d-byte key", damaged, len(key))
		}
		if kept, err := store.Get(matrixPickleKeyName); err != nil || kept != damaged {
			t.Fatalf("damaged entry %q was replaced by %q, %v", damaged, kept, err)
		}
	}

	// A store that cannot be read is not the same as a store without a key.
	unreadable := matrixPickleUnreadableSecrets{Memory: secrets.NewMemory()}
	c.secrets = unreadable
	if _, err = c.matrixPickleKey(); err == nil {
		t.Fatal("an unreadable secret store returned a key")
	}
	if _, err = unreadable.Memory.Get(matrixPickleKeyName); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("a key was saved over an unreadable store: %v", err)
	}
}
