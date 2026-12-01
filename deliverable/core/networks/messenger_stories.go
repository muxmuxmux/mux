//go:build !no_messenger

package networks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	meta "go.mau.fi/mautrix-meta/pkg/connector"
	"go.mau.fi/mautrix-meta/pkg/messagix/graphql"
	"maunium.net/go/mautrix/bridgev2"
)

type MessengerStoryOwner struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"__typename"`
}

type MessengerStoryItem struct {
	ID      string `json:"id"`
	Created int64  `json:"creation_time"`
	Expires int64  `json:"expiration_time"`
	Card    struct {
		Type string `json:"story_card_type"`
		Text string `json:"text"`
	} `json:"story_card_info"`
	Seen struct {
		Viewed bool `json:"is_seen_by_viewer"`
	} `json:"story_card_seen_state"`
}

type messengerStoryEdge[T any] struct {
	Node T `json:"node"`
}

type messengerStoryConnection[T any] struct {
	Edges []messengerStoryEdge[T] `json:"edges"`
}

type MessengerStoryBucket struct {
	ID    string                                       `json:"id"`
	Owner MessengerStoryOwner                          `json:"story_bucket_owner"`
	Items messengerStoryConnection[MessengerStoryItem] `json:"unified_stories_with_notes"`
}

var (
	ErrMessengerStorySession   = errors.New("session unavailable")
	ErrMessengerStoryRateLimit = errors.New("rate limited")
	ErrMessengerStoryResponse  = errors.New("response unavailable")
)

type messengerStoryTrayData struct {
	Me struct {
		Buckets *messengerStoryConnection[MessengerStoryBucket] `json:"unified_stories_buckets"`
	} `json:"me"`
}

func MessengerStoryTray(ctx context.Context, login *bridgev2.UserLogin) ([]MessengerStoryBucket, int, error) {
	vars := map[string]any{
		"bucketsCount": 25, "extendedViewerInitialBucketID": nil, "includeInitialBucket": false,
		"isFbNotesIncluded": true, "pinnedIDs": []string{}, "scale": 1, "storiesTrayType": "ALL",
	}
	var data messengerStoryTrayData
	code, err := messengerStoryRead(ctx, login, graphql.StoryTrayQuery, vars, &data)
	if err != nil {
		return nil, code, err
	}
	if data.Me.Buckets == nil || data.Me.Buckets.Edges == nil {
		return nil, code, ErrMessengerStoryResponse
	}
	buckets := make([]MessengerStoryBucket, 0, min(25, len(data.Me.Buckets.Edges)))
	for _, edge := range data.Me.Buckets.Edges[:min(25, len(data.Me.Buckets.Edges))] {
		buckets = append(buckets, edge.Node)
	}
	return buckets, code, nil
}

type messengerMediaItem struct {
	ID          string `json:"id"`
	Attachments []struct {
		Media struct {
			Image struct {
				URI string `json:"uri"`
			} `json:"image"`
			PlayableURL   string `json:"playable_url"`
			VideoDelivery struct {
				Result struct {
					Progressive []struct {
						URL string `json:"progressive_url"`
					} `json:"progressive_urls"`
				} `json:"videoDeliveryResponseResult"`
			} `json:"videoDeliveryResponseFragment"`
		} `json:"media"`
	} `json:"attachments"`
}

type messengerStoryMediaData struct {
	Nodes []struct {
		ID        string                                       `json:"id"`
		Stories   messengerStoryConnection[messengerMediaItem] `json:"unified_stories"`
		WithNotes messengerStoryConnection[messengerMediaItem] `json:"unified_stories_with_notes"`
	} `json:"nodes"`
}

func MessengerStoryMedia(ctx context.Context, login *bridgev2.UserLogin, bucketID, itemID string) (string, string, int, error) {
	vars := map[string]any{
		"bucketIDs": []string{bucketID}, "scale": 1, "blur": 10,
		"shouldEnableArmadilloStoryReply": true, "shouldEnableLiveInStories": true,
		"feedbackSource": 65, "useDefaultActor": false, "feedLocation": "COMET_MEDIA_VIEWER",
		"focusCommentID": nil, "shouldDeferLoad": false, "isStoriesArchive": false,
		"__relay_internal__pv__IsWorkUserrelayprovider": false,
	}
	var data messengerStoryMediaData
	code, err := messengerStoryRead(ctx, login, graphql.StoryBucketQuery, vars, &data)
	if err != nil {
		return "", "", code, err
	}
	mediaURL, kind := data.find(bucketID, itemID)
	if mediaURL == "" {
		return "", "", code, ErrMessengerStoryResponse
	}
	return mediaURL, kind, code, nil
}

func (data messengerStoryMediaData) find(bucketID, itemID string) (string, string) {
	for _, bucket := range data.Nodes {
		if bucket.ID != bucketID {
			continue
		}
		for _, edges := range [][]messengerStoryEdge[messengerMediaItem]{bucket.Stories.Edges, bucket.WithNotes.Edges} {
			for _, edge := range edges {
				if edge.Node.ID != itemID {
					continue
				}
				for _, attachment := range edge.Node.Attachments {
					media := attachment.Media
					for _, rendition := range media.VideoDelivery.Result.Progressive {
						if rendition.URL != "" {
							return rendition.URL, "video"
						}
					}
					if media.PlayableURL != "" {
						return media.PlayableURL, "video"
					}
					if media.Image.URI != "" {
						return media.Image.URI, "image"
					}
				}
			}
		}
	}
	return "", ""
}

func messengerStoryRead(ctx context.Context, login *bridgev2.UserLogin, operation string, vars map[string]any, data any) (int, error) {
	if login == nil {
		return 0, ErrMessengerStorySession
	}
	client, ok := login.Client.(*meta.MetaClient)
	if !ok || client.Client == nil || !client.Client.IsAuthenticatedAndLoaded() {
		return 0, ErrMessengerStorySession
	}
	response, body, err := client.Client.GetHTTP().MakeGraphQLRequest(ctx, operation, vars)
	var status int
	if response != nil {
		status = response.StatusCode
	}
	if err != nil {
		return status, ErrMessengerStoryResponse
	}
	return status, decodeMessengerStoryResponse(status, body, data)
}

func decodeMessengerStoryResponse(status int, body []byte, data any) error {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden || status/100 == 3:
		return ErrMessengerStorySession
	case status == http.StatusTooManyRequests:
		return ErrMessengerStoryRateLimit
	case status != http.StatusOK:
		return ErrMessengerStoryResponse
	}
	var envelope struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	if decoder.Decode(&envelope) != nil {
		return ErrMessengerStoryResponse
	}
	for _, issue := range envelope.Errors {
		msg := strings.ToLower(issue.Message)
		switch {
		case strings.Contains(msg, "challenge") || strings.Contains(msg, "checkpoint") || strings.Contains(msg, "log in"):
			return ErrMessengerStorySession
		case strings.Contains(msg, "rate limit") || strings.Contains(msg, "too many requests"):
			return ErrMessengerStoryRateLimit
		}
	}
	if len(envelope.Errors) != 0 || len(envelope.Data) == 0 || bytes.Equal(envelope.Data, []byte("null")) || json.Unmarshal(envelope.Data, data) != nil {
		return ErrMessengerStoryResponse
	}
	return nil
}
