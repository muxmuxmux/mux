//go:build !no_linkedin

package networks

import (
	linkedin "go.mau.fi/mautrix-linkedin/pkg/connector"
	"maunium.net/go/mautrix/bridgev2"
)

func init() {
	register(&Network{
		ID:          "linkedin",
		DisplayName: "LinkedIn",
		New:         newLinkedIn,
		// The password flow signs in from a non-browser client, which LinkedIn is likelier to
		// challenge (chat-networks.md, safety.md); most offers only the webview cookie login.
		LoginFlows: []string{linkedin.FlowIDCookies},
	})
}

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
	if err = cfg.PostProcess(); err != nil {
		return nil, err
	}
	return connector, nil
}
