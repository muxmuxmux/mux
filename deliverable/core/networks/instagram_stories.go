//go:build !no_instagram

package networks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"

	"net/http"
	"strings"
	"time"

	"go.mau.fi/mautrix-meta/pkg/igconnector"
	"go.mau.fi/mautrix-meta/pkg/instameow"
	"go.mau.fi/mautrix-meta/pkg/messagix/cookies"

	"go.mau.fi/mautrix-meta/pkg/messagix/responses"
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

// InstagramStoryOwnID is the provider user ID, distinct from the bridge login's FBID.
func InstagramStoryOwnID(login *bridgev2.UserLogin) string {
	client, err := instagramStoryClient(login)
	if err != nil {
		return ""
	}
	return client.GetCookies().Get(cookies.IGCookieDSUserID)
}

// InstagramStoryIdentity maps a provider user ID to the canonical bridge FBID.
func InstagramStoryIdentity(ctx context.Context, login *bridgev2.UserLogin, providerID, fbid string) string {
	if fbid != "" {
		return fbid
	}
	if login == nil {
		return ""
	}
	client, ok := login.Client.(*igconnector.IGClient)
	if !ok || client.Main == nil || client.Main.DB == nil {
		return ""
	}
	id, err := client.Main.DB.GetFBIDForIGUser(ctx, providerID)
	if err != nil || id <= 0 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}

// InstagramStoryTray reads the existing login's tray without sending a view receipt.
// The caller owns request spacing and must stop on a session error.
func InstagramStoryTray(ctx context.Context, login *bridgev2.UserLogin) ([]responses.ReelInfo, string, int, error) {
	client, err := instagramStoryClient(login)
	if err != nil {
		return nil, "preflight", 0, err
	}
	status, body, err := instagramReadOnce(ctx, client, http.MethodGet, instagramStoryTrayURL, nil, nil)
	if err != nil {
		return nil, "request", status, err
	}
	if status != http.StatusOK {
		_, err := parseInstagramStoryTray(status, body)
		return nil, "request", status, err
	}
	tray, err := parseInstagramStoryTray(status, body)
	return tray, "parse", status, err
}

type InstagramStoryBackoff struct{ Wait time.Duration }

func (e InstagramStoryBackoff) Error() string { return ErrInstagramStoryRateLimit.Error() }
func (e InstagramStoryBackoff) Unwrap() error { return ErrInstagramStoryRateLimit }

func instagramReadOnce(ctx context.Context, client *instameow.Client, method, endpoint string, form url.Values, extra http.Header) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, ErrInstagramStoryResponse
	}
	transport := client.GetHTTP()
	if transport == nil || transport.GetHTTPClient() == nil {
		return 0, nil, ErrInstagramStorySession
	}
	request.Header = transport.BuildHeaders(true, false)
	request.Header.Set("X-Requested-With", "XMLHttpRequest")
	request.Header.Set("Referer", "https://www.instagram.com/")
	if request.Header.Get("X-IG-App-ID") == "" {
		request.Header.Set("X-IG-App-ID", "936619743392459")
	}
	for key, values := range extra {
		request.Header[key] = values
	}
	if form != nil {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	}
	httpClient := *transport.GetHTTPClient()
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := httpClient.Do(request)
	if err != nil {
		return 0, nil, ErrInstagramStoryResponse
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return response.StatusCode, nil, InstagramStoryBackoff{Wait: instagramRetryAfter(response.Header.Get("Retry-After"), time.Now())}
	}
	const responseLimit = 4 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, responseLimit+1))
	if err != nil || len(body) > responseLimit {
		return response.StatusCode, nil, ErrInstagramStoryResponse
	}
	return response.StatusCode, body, nil
}

func instagramRetryAfter(value string, now time.Time) time.Duration {
	if seconds, err := strconv.ParseInt(value, 10, 32); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if deadline, err := http.ParseTime(value); err == nil && deadline.After(now) {
		return deadline.Sub(now)
	}
	return 0
}

func parseInstagramStoryTray(status int, body []byte) ([]responses.ReelInfo, error) {
	if err := instagramResponseError(status, body); err != nil {
		return nil, err
	}
	var envelope struct {
		Tray   []responses.ReelInfo `json:"tray"`
		Status string               `json:"status"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if decoder.Decode(&envelope) != nil || envelope.Status != "ok" || envelope.Tray == nil {
		return nil, ErrInstagramStoryResponse
	}
	return envelope.Tray, nil
}

func instagramResponseError(status int, body []byte) error {
	if status >= 300 && status < 400 || status == http.StatusUnauthorized || status == http.StatusForbidden {
		return ErrInstagramStorySession
	}
	if status == http.StatusTooManyRequests {
		return ErrInstagramStoryRateLimit
	}
	var envelope struct {
		Message       string                     `json:"message"`
		ErrorType     string                     `json:"error_type"`
		Challenge     json.RawMessage            `json:"challenge"`
		CheckpointURL string                     `json:"checkpoint_url"`
		Errors        []struct{ Message string } `json:"errors"`
	}
	if json.Unmarshal(body, &envelope) != nil {
		return ErrInstagramStoryResponse
	}
	detail := envelope.Message + " " + envelope.ErrorType
	for _, issue := range envelope.Errors {
		detail += " " + issue.Message
	}
	detail = strings.ToLower(detail)
	if strings.Contains(detail, "feedback_required") || strings.Contains(detail, "rate_limit") ||
		strings.Contains(detail, "please wait a few minutes") {
		return ErrInstagramStoryRateLimit
	}
	if envelope.CheckpointURL != "" || len(envelope.Challenge) > 0 && string(envelope.Challenge) != "null" ||
		strings.Contains(detail, "challenge") || strings.Contains(detail, "checkpoint") || strings.Contains(detail, "login_required") {
		return ErrInstagramStorySession
	}
	if status != http.StatusOK {
		return ErrInstagramStoryResponse
	}
	return nil
}

// InstagramStoryReel retrieves one known tray reel with the same linked login.
func InstagramStoryReel(ctx context.Context, login *bridgev2.UserLogin, reelID string) (*responses.ReelInfo, error) {
	client, err := instagramStoryClient(login)
	if err != nil {
		return nil, err
	}
	endpoint := "https://i.instagram.com/api/v1/feed/reels_media/?" + url.Values{"reel_ids": {reelID}}.Encode()
	status, body, err := instagramReadOnce(ctx, client, http.MethodGet, endpoint, nil, nil)
	if err != nil {
		return nil, err
	}
	return parseInstagramStoryReel(reelID, status, body)
}

func parseInstagramStoryReel(reelID string, status int, body []byte) (*responses.ReelInfo, error) {
	if err := instagramResponseError(status, body); err != nil {
		return nil, err
	}
	var reels responses.ReelInfoResponse
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if decoder.Decode(&reels) != nil || reels.Status != "ok" {
		return nil, ErrInstagramStoryResponse
	}
	if reel, ok := reels.Reels[reelID]; ok {
		if reel.ID == nil {
			reel.ID = reelID
		}
		return &reel, nil
	}
	for _, reel := range reels.ReelsMedia {
		if fmt.Sprint(reel.ID) == reelID {
			return &reel, nil
		}
	}
	return nil, ErrInstagramStoryResponse
}
