//go:build !no_messenger

package networks

import (
	"errors"
	"net/http"
	"testing"
)

func TestMessengerStoryTrayShape(t *testing.T) {
	body := []byte(`{"data":{"me":{"unified_stories_buckets":{"edges":[{"node":{
		"id":"fixture-bucket","story_bucket_owner":{"id":"10001","name":"Alice","__typename":"User"},
		"unified_stories_with_notes":{"edges":[{"node":{"id":"fixture-story",
			"expiration_time":1796260000,"creation_time":1796173600,
			"story_card_info":{"story_card_type":"PHOTO"},
			"story_card_seen_state":{"is_seen_by_viewer":true}}}]}}}]}}}}`)
	var tray messengerStoryTrayData
	if err := decodeMessengerStoryResponse(http.StatusOK, body, &tray); err != nil {
		t.Fatal(err)
	}
	bucket := tray.Me.Buckets.Edges[0].Node
	item := bucket.Items.Edges[0].Node
	if bucket.ID != "fixture-bucket" || bucket.Owner.ID != "10001" || item.ID != "fixture-story" ||
		item.Created != 1796173600 || item.Expires != 1796260000 || !item.Seen.Viewed {
		t.Fatalf("unexpected tray fixture: %+v, %+v", bucket, item)
	}
}

func TestMessengerStoryReadStopsOnChallengeOrRateLimit(t *testing.T) {
	for _, tt := range []struct {
		status int
		body   string
		want   error
	}{
		{302, "", ErrMessengerStorySession},
		{403, "", ErrMessengerStorySession},
		{429, "", ErrMessengerStoryRateLimit},
		{200, `{"errors":[{"message":"Checkpoint required for fixture"}]}`, ErrMessengerStorySession},
		{200, `{"errors":[{"message":"unrelated fixture detail"}]}`, ErrMessengerStoryResponse},
	} {
		err := decodeMessengerStoryResponse(tt.status, []byte(tt.body), nil)
		if !errors.Is(err, tt.want) {
			t.Errorf("status %d: got %v, want %v", tt.status, err, tt.want)
		}
	}
}

func TestMessengerStoryMediaNeedsExactBucketAndItem(t *testing.T) {
	body := []byte(`{"data":{"nodes":[{"id":"fixture-bucket","unified_stories":{"edges":[{"node":{
		"id":"fixture-story","attachments":[{"media":{"videoDeliveryResponseFragment":{"videoDeliveryResponseResult":{
		"progressive_urls":[{"progressive_url":"https://fixture.fbcdn.net/story.mp4"}]}}}}]}}]}}]}}`)
	var media messengerStoryMediaData
	if err := decodeMessengerStoryResponse(http.StatusOK, body, &media); err != nil {
		t.Fatal(err)
	}
	if url, kind := media.find("fixture-bucket", "fixture-story"); url != "https://fixture.fbcdn.net/story.mp4" || kind != "video" {
		t.Fatalf("unexpected fixture media: %q %q", url, kind)
	}
	if url, _ := media.find("fixture-bucket", "fixture"); url != "" {
		t.Fatal("partial item ID matched")
	}
	if url, _ := media.find("other-bucket", "fixture-story"); url != "" {
		t.Fatal("wrong bucket matched")
	}
}
