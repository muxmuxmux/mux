package reddit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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
	c := newClient(New("TestBrowser/1.0"), login)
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
	c.meta().Invites = map[id.RoomID]*ChatRequest{"!fixture:example.com": {}}
	c.mu.Unlock()
	if raw := <-saved; !strings.Contains(string(raw), "!fixture:example.com") || strings.Contains(string(raw), "guard") {
		t.Fatalf("saved metadata = %s", raw)
	}
}

// TestRenewalLeavesTheLoginReadable renews a session against a chat page that does not answer: the
// account's own ID, which every send needs, and its chat requests stay readable meanwhile.
func TestRenewalLeavesTheLoginReadable(t *testing.T) {
	asked, answer := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chat/" {
			close(asked)
			<-answer
			http.Redirect(w, r, "/login/", http.StatusFound)
		}
	}))
	t.Cleanup(srv.Close)
	rc := New("TestBrowser/1.0")
	rc.WebURL, rc.HomeserverURL = srv.URL, srv.URL
	c := newClient(rc, &bridgev2.UserLogin{UserLogin: &database.UserLogin{ID: "fixture", Metadata: &UserLoginMetadata{
		UserID: me, Cookies: map[string]string{"reddit_session": "good"}}}})
	renewed := make(chan error, 1)
	go func() { renewed <- c.ensureSession(context.Background(), true) }()
	<-asked
	read := make(chan id.UserID, 1)
	go func() {
		c.ChatRequests()
		read <- c.ownID()
	}()
	select {
	case got := <-read:
		if got != me {
			t.Errorf("own ID = %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Error("the login could not be read during a renewal")
	}
	close(answer)
	if err := <-renewed; !errors.Is(err, ErrSessionRejected) {
		t.Fatalf("renewal = %v", err)
	}
}
