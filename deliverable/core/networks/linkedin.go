//go:build !no_linkedin

package networks

import (
	linkedin "go.mau.fi/mautrix-linkedin/pkg/connector"
	"go.mau.fi/mautrix-meta/pkg/messagix/useragent"
	"maunium.net/go/mautrix/bridgev2"
)

// LinkedInPasswordHint is added once to the password step: the user chose this flow, and it signs
// in from a non-browser client, which LinkedIn is likelier to challenge (safety.md).
const LinkedInPasswordHint = "LinkedIn may ask you to verify it's you."

// LinkedInCookieUserAgent is the desktop Chrome user agent of LinkedIn's cookie step. LinkedIn's
// mobile sign-in page shows little more than a Google button in a phone's web view
// (chat-networks.md); mautrix-meta keeps this user agent current with each release set.
const LinkedInCookieUserAgent = useragent.UserAgent

func init() {
	register(&Network{
		ID:          "linkedin",
		DisplayName: "LinkedIn",
		New:         newLinkedIn,
		// Cookies first and recommended; email and password often fails (login-and-health.md).
		LoginFlows:      []string{linkedin.FlowIDCookies, linkedin.FlowIDPassword},
		Recommended:     linkedin.FlowIDCookies,
		RecommendReason: "Most reliable",
		// The connector reads only LinkedIn's newer sign-in page, which LinkedIn does not serve to
		// every client; elsewhere it falls back to the web view (chat-networks.md).
		FlowLabels: map[string]bridgev2.LoginFlow{linkedin.FlowIDPassword: {
			Name:        "Email and password (may not work)",
			Description: "LinkedIn often refuses this sign-in; you then continue on linkedin.com",
		}},
		AdjustLoginStep: adjustLinkedInStep,
	})
}

func adjustLinkedInStep(step *bridgev2.LoginStep) {
	switch {
	case step.StepID == linkedin.PasswordLoginStepID:
		if step.Instructions == "" {
			step.Instructions = LinkedInPasswordHint
		} else {
			step.Instructions += " " + LinkedInPasswordHint
		}
	case step.Type == bridgev2.LoginStepTypeCookies && step.CookiesParams != nil:
		if step.CookiesParams.UserAgent == "" {
			step.CookiesParams.UserAgent = LinkedInCookieUserAgent
		}
		for i := range step.CookiesParams.Fields {
			if step.CookiesParams.Fields[i].ID == linkedin.CookieLoginXLITrackField {
				step.CookiesParams.Fields[i].Pattern = LinkedInXLITrackPattern
			}
		}
	}
}

// LinkedInXLITrackPattern only accepts the X-LI-Track header of LinkedIn's signed-in web app. The
// sign-in page sends its own X-LI-Track first, which the connector would replace with a built-in
// default (chat-networks.md); the field fills once the feed's requests send voyager-web's.
const LinkedInXLITrackPattern = `"mpName"\s*:\s*"voyager-web"`

func newLinkedIn(s *Settings) (bridgev2.NetworkConnector, error) {
	connector := &linkedin.LinkedInConnector{}
	cfg, err := loadDefaults[linkedin.Config](connector)
	if err != nil {
		return nil, err
	}
	// Plain names, without the upstream " (LinkedIn)" suffix, so name suggestions can match them
	// (people.md).
	cfg.DisplaynameTemplate = `{{ with .Organization }}{{ . }}{{ else }}{{ .FirstName }}{{ with .LastName }} {{ . }}{{ end }}{{ end }}`
	cfg.LogRedactedLoginResponses = false
	if s != nil && s.LinkedIn.SyncConversations > 0 {
		cfg.Sync.UpdateLimit, cfg.Sync.CreateLimit = s.LinkedIn.SyncConversations, s.LinkedIn.SyncConversations
	}
	if err = cfg.PostProcess(); err != nil {
		return nil, err
	}
	return connector, nil
}
