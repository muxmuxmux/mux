//go:build goolm

package matrix

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/id"
)

// TestMetadataSaveWaitsForTheLock marshals a login's metadata, as every save does, while its client
// holds the lock to change a map: the save waits and then carries the whole change.
func TestMetadataSaveWaitsForTheLock(t *testing.T) {
	login := &bridgev2.UserLogin{UserLogin: &database.UserLogin{ID: "fixture", Metadata: &UserLoginMetadata{}}}
	c := newClient(&MatrixConnector{}, login)
	c.mu.Lock()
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
	c.meta().Invites = map[id.RoomID]*Invite{"!fixture:example.com": {}}
	c.mu.Unlock()
	if raw := <-saved; !strings.Contains(string(raw), "!fixture:example.com") || strings.Contains(string(raw), "guard") {
		t.Fatalf("saved metadata = %s", raw)
	}
}
