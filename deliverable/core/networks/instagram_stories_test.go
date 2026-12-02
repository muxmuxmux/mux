//go:build !no_instagram

package networks

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
)

func TestParseInstagramStoryTray(t *testing.T) {
	const fixture = `{"status":"ok","tray":[{"id":"4101","user":{"pk":"4101"},"seen":1800000000,"expiring_at":1800086400,"items":[{"expiring_at":1800086400}]}]}`
	result, err := parseInstagramStoryTray(http.StatusOK, []byte(fixture))
	tray := result.Reels
	if err != nil || len(tray) != 1 || tray[0].ID != json.Number("4101") || tray[0].Seen != 1800000000 ||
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

func TestParseInstagramNotes(t *testing.T) {
	const body = `{"data":{"xdt_get_inbox_tray_items":{"inbox_tray_items":[{"inbox_tray_item_id":"6101","note_dict":{"text":"Hello from Alice","author_id":"4101","audience":1,"1lcreated_at":1800000000}},{"inbox_tray_item_id":"6102"}]}}}`
	notes, err := parseInstagramNotes([]byte(body))
	if err != nil || len(notes) != 1 || notes[0].Author != "4101" || notes[0].ID != "6101" ||
		notes[0].Audience == nil || *notes[0].Audience != 1 || notes[0].Expires != 1800086400 {
		t.Fatalf("unexpected notes result %#v, %v", notes, err)
	}
	if _, err := parseInstagramNotes([]byte(`{"errors"
	"encoding/json":[{"message":"Unsupported request"}],"data":{}}`)); !errors.Is(err, ErrInstagramStoryResponse) {
		t.Fatalf("unexpected GraphQL failure %v", err)
	}
	if _, err := parseInstagramNotes([]byte(`{"status":"fail","message":"checkpoint_required"}`)); !errors.Is(err, ErrInstagramStorySession) {
		t.Fatalf("unexpected checkpoint result %v", err)
	}
}

func TestParseInstagramStoryReel(t *testing.T) {
	const fixture = `{"status":"ok","reels":{"4101":{"user":{"pk":4101},"seen":1800000000,"items":[{"pk":"5101","taken_at":1800000000,"expiring_at":1800086400,"media_type":1,"image_versions2":{"candidates":[{"url":"https://image.cdninstagram.com/alice.jpg"}]}}]}}}`
	reel, err := parseInstagramStoryReel("4101", http.StatusOK, []byte(fixture))
	if err != nil || reel.ID != "4101" || len(reel.Items) != 1 ||
		reel.Items[0].Pk.String() != "5101" || len(reel.Items[0].ImageVersions2.Candidates) != 1 {
		t.Fatalf("unexpected reel result %#v, %v", reel, err)
	}
	if _, err := parseInstagramStoryReel("4102", http.StatusOK, []byte(fixture)); !errors.Is(err, ErrInstagramStoryResponse) {
		t.Fatalf("unexpected unrelated reel result %v", err)
	}
}

func TestInstagramTrayDecodesOnlyDiscoveryFields(t *testing.T) {
	const fixture = `{"tray":[
	  {"id":4101,"seen_at":1800000000.5,"expiring_at":"1800086400","latest_reel_media":"1800000000",
	   "user":{"pk":4101,"id":4101,"fbid_v2":5101,"username":"alice","friendship_status":"ignored"},
	   "items":[{"pk":"6101","taken_at":"1800000000","image_versions2":[1]},null]},
	  {"id":{"invalid":true},"user":{"pk":4102},"items":[{}]},
	  {"user":{"id":4103},"latest_reel_media":1800000000,"expiring_at":1800086400}
	]}`
	tray, err := parseInstagramStoryTray(http.StatusOK, []byte(fixture))
	if err != nil || tray.Returned != 3 || tray.Items != 4 || tray.Malformed != 1 || len(tray.Reels) != 2 {
		t.Fatalf("unexpected tray %+v: %v", tray, err)
	}
	reel := tray.Reels[0]
	if reel.User.FbidV2 != "5101" || reel.Seen != 1800000000 || reel.Items[0].Pk.String() != "6101" || reel.Items[1] != nil ||
		tray.Reels[1].ID != json.Number("4103") {
		t.Fatalf("unexpected discovery projection: %+v", tray.Reels)
	}
}

func TestInstagramTrayUnknownResponseHasSafeReason(t *testing.T) {
	for body, want := range map[string]string{
		"<html>":                      "html_body",
		`{"status":"ok"}`:             "missing_tray",
		`{"tray":{}}`:                 "invalid_tray",
		`{"status":"fail","tray":[]}`: "provider_status",
	} {
		got, err := parseInstagramStoryTray(http.StatusOK, []byte(body))
		if !errors.Is(err, ErrInstagramStoryResponse) || got.ParseReason != want {
			t.Fatalf("reason %q, want %q, err %v", got.ParseReason, want, err)
		}
	}
}

func TestInstagramTrayWebJSONFraming(t *testing.T) {
	tray, err := parseInstagramStoryTray(http.StatusOK, []byte("  for (;;); \n"+`{"tray":[]}`))
	if err != nil || tray.Returned != 0 || tray.ParseReason != "" {
		t.Fatalf("prefixed JSON rejected: %+v, %v", tray, err)
	}
	_, err = parseInstagramStoryTray(http.StatusOK, []byte("for (;;);"+`{"message":"checkpoint_required"}`))
	if !errors.Is(err, ErrInstagramStorySession) {
		t.Fatalf("prefixed checkpoint did not stop the session: %v", err)
	}
	for body, want := range map[string]string{"": "empty_body", "not JSON": "invalid_json", "\x1f\x8b": "gzip_body"} {
		got, err := parseInstagramStoryTray(http.StatusOK, []byte(body))
		if !errors.Is(err, ErrInstagramStoryResponse) || got.ParseReason != want {
			t.Fatalf("reason %q, want %q, err %v", got.ParseReason, want, err)
		}
	}
}

func TestInstagramStoryWebProfileAndSeenForm(t *testing.T) {
	headers := http.Header{}
	applyInstagramWebHeaders(headers, "fixture-csrf", "")
	if headers.Get("Origin") != "https://www.instagram.com" || headers.Get("X-CSRFToken") != "fixture-csrf" ||
		headers.Get("X-IG-WWW-Claim") != "0" || headers.Get("Sec-Fetch-Mode") != "cors" ||
		headers.Get("X-ASBD-ID") == "" {
		t.Fatalf("unexpected header profile %v", instagramHeaderNames(headers))
	}
	if instagramContentType("text/html; charset=utf-8") != "html" || instagramContentType("application/json") != "json" {
		t.Fatal("unexpected content type class")
	}
	form := instagramSeenForm("4101", "5101", "6101", 100, 110)
	if form.Get("reelMediaOwnerId") != "4101" || form.Get("reelId") != "5101" || form.Get("reelMediaId") != "6101" ||
		form.Get("reelMediaTakenAt") != "100" || form.Get("viewSeenAt") != "110" {
		t.Fatalf("wrong receipt form: %v", form)
	}
	if instagramSeenForm("invalid", "5101", "6101", 100, 110) != nil {
		t.Fatal("accepted invalid owner")
	}
}
