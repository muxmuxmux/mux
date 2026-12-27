package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// steamAvatarHeldTransport answers every request with body once release is closed, and says on
// started that a request is waiting.
type steamAvatarHeldTransport struct {
	started chan struct{}
	release chan struct{}
	body    []byte
}

func (h *steamAvatarHeldTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	h.started <- struct{}{}
	select {
	case <-h.release:
	case <-req.Context().Done():
		return nil, req.Context().Err()
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(h.body)), Request: req}, nil
}

// TestSteamAvatarDownloadLeavesSteamCallsFree: while steam.avatar waits for its download, other
// Steam calls are answered, and the picture is still applied once the download arrives.
func TestSteamAvatarDownloadLeavesSteamCallsFree(t *testing.T) {
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	c, err := New(Config{DataDir: t.TempDir(), LogLevel: "warn", Networks: []string{"none"}, SteamAndroid: true, SecretsKey: key})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)

	const account = "steam/76561197960265770"
	const peer = "76561197960265771"
	hash := strings.Repeat("b", 40)
	call(t, c, "steam.register", map[string]any{"id": account, "account": steamCredentials{"fixture", "fixture-only"}})
	call(t, c, "steam.roster", map[string]any{"id": account, "friends": []steamRosterFriend{{ID: peer, Name: "Alice", AvatarHash: hash}}})

	var photo bytes.Buffer
	if err = jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	held := &steamAvatarHeldTransport{started: make(chan struct{}, 1), release: make(chan struct{}), body: photo.Bytes()}
	previous := steamAvatarHTTP.Transport
	steamAvatarHTTP.Transport = held
	t.Cleanup(func() { steamAvatarHTTP.Transport = previous })

	// request makes one API call and reports its error, so it can run off the test's goroutine.
	request := func(method string, params any) error {
		raw, _ := json.Marshal(map[string]any{"method": method, "params": params})
		var resp struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal(c.Call(raw), &resp); err != nil {
			return err
		}
		if !resp.OK {
			return errors.New(resp.Error)
		}
		return nil
	}
	avatar := make(chan error, 1)
	go func() {
		avatar <- request("steam.avatar", map[string]any{"id": account, "peer": peer, "avatar_hash": hash})
	}()
	select {
	case <-held.started:
	case err = <-avatar:
		t.Fatalf("steam.avatar ended without a download: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("steam.avatar did not start its download")
	}

	other := make(chan error, 1)
	go func() { other <- request("steam.accounts", nil) }()
	select {
	case err = <-other:
		if err != nil {
			t.Fatalf("steam.accounts during the download: %v", err)
		}
	case <-time.After(2 * time.Second):
		close(held.release)
		t.Fatal("steam.accounts waited for the avatar download")
	}

	close(held.release)
	select {
	case err = <-avatar:
		if err != nil {
			t.Fatalf("steam.avatar: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("steam.avatar did not finish")
	}
	var applied string
	if err = c.Store.DB.QueryRowContext(c.ctx, `SELECT avatar FROM most_identity WHERE network = 'steam' AND native_id = ?`,
		peer).Scan(&applied); err != nil || !strings.HasPrefix(applied, "mxc://most.local/") {
		t.Fatalf("the downloaded picture was not applied: %q, %v", applied, err)
	}
}
