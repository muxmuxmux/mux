package finder

import (
	"context"

	"github.com/oapi-codegen/nullable"
	"github.com/portpowered/go-icloud/pkg/icloud"
)

// Embed AuthContext so credentials saved before renewal support still decode.
type appleCredentials struct {
	icloud.AuthContext
	TrustToken         string                    `json:"trustToken,omitempty"`
	AccountCountryCode nullable.Nullable[string] `json:"accountCountryCode,omitempty"`
}

// Resume replaces an expired Find My session using only Apple’s saved-session flow.
// The account owner closes the old session after successfully installing the result.
func (s *appleSession) Resume(ctx context.Context) (Session, error) {
	credentials := s.credentials
	credentials.AuthContext = s.Authentication()
	return s.apple.resume(ctx, credentials, s.LastResponses())
}

func (a *Apple) resume(ctx context.Context, credentials appleCredentials, updates []icloud.ResponseMetadata) (Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var token string
	if credentials.SessionToken != nil {
		token = *credentials.SessionToken
	}
	renewed, err := a.sdk.ResumeSession(ctx, icloud.ResumeSessionRequest{
		Auth: icloud.SavedSessionCredentials{
			ChinaMainland: credentials.ChinaMainland, ClientID: credentials.ClientID,
			Cookies: credentials.Cookies, Headers: credentials.Headers, SessionToken: token,
			SetupServiceURL: credentials.SetupServiceURL,
		},
		// Find My has already rejected this service session. Ask Apple to renew it directly.
		ForceRefresh: true, TrustToken: credentials.TrustToken,
		AccountCountryCode: credentials.AccountCountryCode, ResponseUpdates: updates,
	})
	if err != nil {
		return nil, appleFailure(err)
	}
	if renewed == nil || renewed.Auth.AccountID == "" {
		return nil, ErrUnavailable
	}
	if renewed.Auth.AccountID != credentials.AccountID || !renewed.TrustedSession ||
		renewed.RequiresTwoFactor || renewed.RequiresTwoStep {
		return nil, ErrSignIn
	}
	session, err := a.open(ctx, appleCredentials{AuthContext: renewed.Auth,
		TrustToken: renewed.TrustToken, AccountCountryCode: renewed.AccountCountryCode})
	if err != nil {
		return nil, appleFailure(err)
	}
	return session, nil
}
