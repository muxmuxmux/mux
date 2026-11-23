package api

import (
	"testing"
)

// TestIncognito: the setting persists, and while it is on neither a read receipt nor typing gets as
// far as the store or a bridge (this core has neither, so reaching them would panic).
func TestIncognito(t *testing.T) {
	dir := t.TempDir()
	c := &Core{cfg: Config{DataDir: dir}}
	if c.incognito() {
		t.Fatal("Incognito is on by default")
	}
	if _, ok, err := c.handleMessages("settings.set_incognito", []byte(`{"on":true}`)); !ok || err != nil {
		t.Fatalf("set_incognito: %v %v", ok, err)
	}
	if err := c.sendReadReceipt(1); err != nil {
		t.Fatal(err)
	}
	if err := c.typing(1, true); err != nil {
		t.Fatal(err)
	}

	again := &Core{cfg: Config{DataDir: dir}}
	if err := again.loadSettings(); err != nil {
		t.Fatal(err)
	}
	res, _, _ := again.handleMessages("settings.get", nil)
	if on, _ := res.(map[string]any)["incognito"].(bool); !on {
		t.Fatalf("Incognito did not persist: %v", res)
	}
}
