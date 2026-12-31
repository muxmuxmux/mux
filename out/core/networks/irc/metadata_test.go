package irc

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
)

// TestMetadataSaveWaitsForTheLock marshals a login's metadata, as every save does, while its client
// holds the lock to change a map: the save waits and then carries the whole change.
func TestMetadataSaveWaitsForTheLock(t *testing.T) {
	login := &bridgev2.UserLogin{UserLogin: &database.UserLogin{ID: "fixture", Metadata: &UserLoginMetadata{}}}
	c := newClient(New(), login)
	c.metaMu.Lock()
	saved := make(chan []byte, 1)
	go func() {
		raw, _ := json.Marshal(login.Metadata)
		saved <- raw
	}()
	select {
	case <-saved:
		t.Fatal("the metadata was read while the client was changing it")
	case <-time.After(100 * time.Millisecond):
	}
	c.meta().Channels = append(c.meta().Channels, "#fixture")
	c.metaMu.Unlock()
	if raw := <-saved; !strings.Contains(string(raw), "#fixture") || strings.Contains(string(raw), "guard") {
		t.Fatalf("saved metadata = %s", raw)
	}
}
