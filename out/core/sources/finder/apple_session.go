package finder

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/oapi-codegen/nullable"
	"github.com/portpowered/go-icloud/pkg/icloud"
)

// Embed AuthContext so credentials saved before renewal support still decode.
type appleCredentials struct {
	icloud.AuthContext
	TrustToken         string                    `json:"trustToken,omitempty"`
	AccountCountryCode nullable.Nullable[string] `json:"accountCountryCode,omitempty"`
}

type appleSavedSessionResumeKey struct{}

func appleResumeFailure(kind icloud.ErrorKind, status int, cause error) *AppleRefreshFailure {
	return &AppleRefreshFailure{&AppleSignInFailure{
		Stage: "renew", SDKOperation: "ResumeSession", Kind: string(kind), Status: status, cause: cause,
	}}
}

func (s *appleSession) savedCredentials() appleCredentials {
	s.credentialsMu.Lock()
	defer s.credentialsMu.Unlock()
	return s.credentials
}

// Find My applies cookie changes to its internal session. Preserve the other Apple
// credential updates from the same successful read for the next foreground session.
func (s *appleSession) rememberSessionResponses(ctx context.Context) {
	s.credentialsMu.Lock()
	defer s.credentialsMu.Unlock()
	credentials := s.credentials
	auth := s.Authentication()
	if ctx.Err() != nil || auth.AccountID != credentials.AccountID ||
		auth.FindMyServiceURL != credentials.FindMyServiceURL {
		return
	}
	// The SDK owns cookie scope, deletion and expiry. Do not reapply its Set-Cookie values.
	credentials.Cookies = auth.Cookies
	responses := appleFindMyRotations(s.rosterHost, s.LastResponses())
	if len(responses) != 0 {
		applied, err := s.apple.sdk.ApplySessionResponses(ctx, icloud.ApplySessionResponsesRequest{
			Session: icloud.ResumeSessionResult{
				Auth: credentials.AuthContext, TrustToken: credentials.TrustToken,
				AccountCountryCode: credentials.AccountCountryCode,
			},
			Responses: responses,
		})
		if err != nil || applied == nil || applied.Session.Auth.AccountID != credentials.AccountID ||
			applied.Session.Auth.FindMyServiceURL != credentials.FindMyServiceURL {
			return
		}
		credentials = appleCredentials{AuthContext: applied.Session.Auth, TrustToken: applied.Session.TrustToken,
			AccountCountryCode: applied.Session.AccountCountryCode}
	}
	s.credentials = credentials
}

func appleFindMyRotations(host string, responses []icloud.ResponseMetadata) []icloud.ResponseMetadata {
	names := []string{"X-Apple-Id-Account-Country", "X-Apple-Session-Token", "X-Apple-Twosv-Trust-Token"}
	var updates []icloud.ResponseMetadata
	for _, response := range responses {
		source, err := url.Parse(response.CookieScopeURL)
		if err != nil || !appleServiceURL(source) || !strings.EqualFold(source.Hostname(), host) ||
			response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
			continue
		}
		values := http.Header{}
		for _, header := range response.Headers {
			if name := http.CanonicalHeaderKey(header.Name); slices.Contains(names, name) {
				values.Add(name, header.Value)
			}
		}
		var headers []icloud.Header
		for _, name := range names {
			if parts := values.Values(name); len(parts) == 1 && parts[0] != "" &&
				strings.IndexFunc(parts[0], func(r rune) bool { return r <= ' ' || r >= 127 }) == -1 {
				headers = append(headers, icloud.Header{Name: name, Value: parts[0]})
			}
		}
		if len(headers) != 0 {
			updates = append(updates, icloud.ResponseMetadata{
				CookieScopeURL: (&url.URL{Scheme: "https", Host: host}).String(),
				StatusCode:     response.StatusCode, Headers: headers,
			})
		}
	}
	return updates
}

// Resume replaces an expired Find My session using only Apple’s saved-session flow.
// The account owner closes the old session after successfully installing the result.
func (s *appleSession) Resume(ctx context.Context, save SaveRenewedSession) (Session, error) {
	return s.apple.resume(ctx, s.savedCredentials(), s.LastResponses(), save)
}

func (a *Apple) resume(ctx context.Context, credentials appleCredentials, updates []icloud.ResponseMetadata, save SaveRenewedSession) (Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var token string
	if credentials.SessionToken != nil {
		token = *credentials.SessionToken
	}
	// Limit the SDK's normal cookie-validation and token fallback to this one resume.
	requestContext := context.WithValue(ctx, appleSavedSessionResumeKey{}, true)
	renewed, err := a.sdk.ResumeSession(requestContext, icloud.ResumeSessionRequest{
		Auth: icloud.SavedSessionCredentials{
			ChinaMainland: credentials.ChinaMainland, ClientID: credentials.ClientID,
			Cookies: credentials.Cookies, Headers: credentials.Headers, SessionToken: token,
			SetupServiceURL: credentials.SetupServiceURL,
		},
		TrustToken:         credentials.TrustToken,
		AccountCountryCode: credentials.AccountCountryCode, ResponseUpdates: updates,
	})
	if err != nil {
		var stopped *AppleRefreshFailure
		if errors.As(err, &stopped) {
			return nil, stopped
		}
		return nil, appleRefreshFailure("renew", "ResumeSession", err)
	}
	if renewed == nil || renewed.Auth.AccountID == "" {
		return nil, appleRefreshFailure("renew", "ResumeSession", ErrUnavailable)
	}
	if renewed.Auth.AccountID != credentials.AccountID || !renewed.TrustedSession ||
		renewed.RequiresTwoFactor || renewed.RequiresTwoStep {
		return nil, appleRefreshFailure("renew", "ResumeSession", ErrSignIn)
	}
	// The SDK checks terms on token renewal and its projected MFA flags depend on
	// the account's HSA version. A validation reply may explicitly require either.
	var approval struct {
		TermsUpdateNeeded    bool `json:"termsUpdateNeeded"`
		HsaChallengeRequired bool `json:"hsaChallengeRequired"`
	}
	if err := json.Unmarshal(renewed.AccountData, &approval); err != nil {
		return nil, appleRefreshFailure("renew", "ResumeSession", ErrUnavailable)
	}
	if approval.TermsUpdateNeeded {
		return nil, appleResumeFailure(icloud.TermsRequired, 0, ErrUnavailable)
	}
	if approval.HsaChallengeRequired {
		return nil, appleRefreshFailure("renew", "ResumeSession", ErrSignIn)
	}
	if _, err := appleFindMyOrigin(renewed.Auth.FindMyServiceURL); err != nil {
		return nil, appleRefreshFailure("open_renewed", "OpenFindMySession", err)
	}
	newCredentials := appleCredentials{AuthContext: renewed.Auth, TrustToken: renewed.TrustToken,
		AccountCountryCode: renewed.AccountCountryCode}
	if save != nil {
		encoded, err := json.Marshal(newCredentials)
		if err != nil || save(encoded) != nil {
			return nil, appleRefreshFailure("saved_session_write", "ResumeSession", ErrUnavailable)
		}
	}
	session, err := a.open(ctx, newCredentials)
	if err != nil {
		return nil, appleRefreshFailure("open_renewed", "OpenFindMySession", err)
	}
	return session, nil
}
