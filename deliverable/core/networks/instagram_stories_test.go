//go:build !no_instagram

package networks

import (
	"errors"
	"net/http"
	"testing"
)

func TestParseInstagramStoryTray(t *testing.T) {
	const fixture = `{"status":"ok","tray":[{"id":"4101","seen":1800000000,"expiring_at":1800086400,"items":[{"expiring_at":1800086400}]}]}`
	tray, err := parseInstagramStoryTray(http.StatusOK, []byte(fixture))
	if err != nil || len(tray) != 1 || tray[0].ID != "4101" || tray[0].Seen != 1800000000 ||
		len(tray[0].Items) != 1 || tray[0].Items[0].ExpiringAt != 1800086400 {
		t.Fatalf("unexpected tray result: %#v, %v", tray, err)
	}
	tests := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"empty tray", 200, `{"status":"ok","tray":[]}`, nil},
		{"checkpoint", 400, `{"status":"fail","checkpoint_url":"/challenge/"}`, ErrInstagramStorySession},
		{"challenge", 200, `{"challenge":{},"status":"fail"}`, ErrInstagramStorySession},
		{"login redirect", 302, "", ErrInstagramStorySession},
		{"forbidden", 403, "", ErrInstagramStorySession},
		{"throttled", 429, "", ErrInstagramStoryRateLimit},
		{"unknown payload", 200, `{"status":"ok"}`, ErrInstagramStoryResponse},
		{"html", 200, "<html>", ErrInstagramStoryResponse},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseInstagramStoryTray(tc.status, []byte(tc.body))
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}
