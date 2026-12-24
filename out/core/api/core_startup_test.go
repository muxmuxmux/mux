package api

import (
	"os"
	"slices"
	"testing"
)

// On a fresh data root the first Tracking pass asks for the next timer, which reads the bridges,
// while New still registers the configured networks. Repeating one network keeps New registering
// long enough for that read to overlap it, so the race detector sees an unguarded registration.
func TestCoreStartRegistersNetworksWhileSourcesReadThem(t *testing.T) {
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	c, err := New(Config{DataDir: t.TempDir(), LogLevel: "warn", Networks: slices.Repeat([]string{"whatsapp"}, 200_000)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)
	c.mu.Lock()
	registered, handle := len(c.bridges), c.bridges["whatsapp"]
	c.mu.Unlock()
	if registered != 1 || handle == nil || handle.net == nil {
		t.Fatalf("registered networks = %d, WhatsApp handle = %+v", registered, handle)
	}
}
