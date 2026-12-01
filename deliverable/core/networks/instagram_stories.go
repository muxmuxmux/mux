//go:build !no_instagram

package networks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"go.mau.fi/mautrix-meta/pkg/igconnector"
	"go.mau.fi/mautrix-meta/pkg/instameow"
	"go.mau.fi/mautrix-meta/pkg/messagix/cookies"
	"go.mau.fi/mautrix-meta/pkg/messagix/responses"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
	"maunium.net/go/mautrix/bridgev2"
)

const instagramStoryTrayURL = "https://www.instagram.com/api/v1/feed/reels_tray/"

var (
	ErrInstagramStorySession   = errors.New("Instagram Stories session unavailable or challenged")
	ErrInstagramStoryRateLimit = errors.New("Instagram Stories rate limited")
	ErrInstagramStoryResponse  = errors.New("Instagram Stories response unavailable")
)

func instagramStoryClient(login *bridgev2.UserLogin) (*instameow.Client, error) {
	if login != nil {
		if ig, ok := login.Client.(*igconnector.IGClient); ok && ig.Client != nil {
			client := ig.Client
			if session := client.GetCookies(); session != nil && session.Get(cookies.IGCookieSessionID) != "" {
				return client, nil
			}
		}
	}
	return nil, ErrInstagramStorySession
}

// InstagramStoryTray reads the existing login's tray without sending a view receipt.
// The caller owns request spacing and must stop on a session error.
func InstagramStoryTray(ctx context.Context, login *bridgev2.UserLogin) ([]responses.ReelInfo, error) {
	client, err := instagramStoryClient(login)
	if err != nil {
		return nil, err
	}
	transport := client.GetHTTP()
	headers := transport.BuildHeaders(true, false)
	headers.Set("X-Requested-With", "XMLHttpRequest")
	headers.Set("Referer", "https://www.instagram.com/")
	if headers.Get("X-IG-App-ID") == "" {
		headers.Set("X-IG-App-ID", "936619743392459")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	res, body, err := transport.MakeRequestOnceNoRedirect(ctx, instagramStoryTrayURL, http.MethodGet, headers, nil, types.NONE)
	if res == nil || (err != nil && res.StatusCode == http.StatusOK) {
		return nil, ErrInstagramStoryResponse
	}
	return parseInstagramStoryTray(res.StatusCode, body)
}

func parseInstagramStoryTray(status int, body []byte) ([]responses.ReelInfo, error) {
	if status >= 300 && status < 400 || status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, ErrInstagramStorySession
	}
	if status == http.StatusTooManyRequests {
		return nil, ErrInstagramStoryRateLimit
	}
	var envelope struct {
		Tray          []responses.ReelInfo `json:"tray"`
		Status        string               `json:"status"`
		Message       string               `json:"message"`
		ErrorType     string               `json:"error_type"`
		Challenge     json.RawMessage      `json:"challenge"`
		CheckpointURL string               `json:"checkpoint_url"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if !json.Valid(body) || decoder.Decode(&envelope) != nil {
		return nil, ErrInstagramStoryResponse
	}
	detail := strings.ToLower(envelope.Message + " " + envelope.ErrorType)
	if envelope.CheckpointURL != "" || len(envelope.Challenge) > 0 && string(envelope.Challenge) != "null" ||
		strings.Contains(detail, "challenge") || strings.Contains(detail, "checkpoint") || strings.Contains(detail, "login_required") {
		return nil, ErrInstagramStorySession
	}
	if status != http.StatusOK || envelope.Status != "ok" || envelope.Tray == nil {
		return nil, ErrInstagramStoryResponse
	}
	return envelope.Tray, nil
}
