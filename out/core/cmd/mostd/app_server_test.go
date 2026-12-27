package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateAppServerRejectsNonLoopbackOrUnscopedBindings(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:8443", "[::1]:8443"} {
		if !validAppListen(addr) {
			t.Errorf("private listen address %q was rejected", addr)
		}
	}
	for _, addr := range []string{":8443", "0.0.0.0:8443", "[::]:8443", "localhost:8443", "192.0.2.5:8443"} {
		if validAppListen(addr) {
			t.Errorf("nonliteral or nonloopback listen address %q was accepted", addr)
		}
	}
	path := filepath.Join(t.TempDir(), "device-credential")
	for _, mode := range []os.FileMode{0o644, 0o600} {
		if err := os.WriteFile(path, []byte(strings.Repeat("A", 43)+"\n"), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := readAppToken(path); (err == nil) != (mode == 0o600) {
			t.Errorf("credential mode %o returned %v", mode, err)
		}
	}
}
