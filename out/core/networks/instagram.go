//go:build !no_instagram

package networks

import (
	"context"
	"errors"

	"go.mau.fi/mautrix-meta/pkg/igconnector"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
	"go.mau.fi/mautrix-meta/pkg/messagix/useragent"
	"go.mau.fi/mautrix-meta/pkg/metaid"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"
)

// InstagramUserAgent is the desktop Chrome user agent of Instagram's Browser step, the one
// mautrix-meta's web requests use, so Instagram sees one browser (chat-networks.md "Instagram").
// The connector's cookie step sets none.
const InstagramUserAgent = useragent.UserAgent

func init() {
	register(&Network{
		ID:          "instagram",
		DisplayName: "Instagram",
		New:         newInstagram,
		// Only the browser cookie step; the connector's password flows (an emulated Android app and
		// a non-browser web sign-in) are likelier to meet a checkpoint (safety.md).
		LoginFlows:      []string{igconnector.FlowIDCookies},
		Recommended:     igconnector.FlowIDCookies,
		RecommendReason: "Least likely to be flagged; Instagram's own checks run on its page",
		FlowLabels: map[string]bridgev2.LoginFlow{igconnector.FlowIDCookies: {
			Name:        "Browser",
			Description: "Sign in on instagram.com",
		}},
		AdjustLoginStep: adjustInstagramStep,
	})
}

func adjustInstagramStep(step *bridgev2.LoginStep) {
	if step.Type != bridgev2.LoginStepTypeCookies || step.CookiesParams == nil {
		return
	}
	if step.CookiesParams.UserAgent == "" {
		step.CookiesParams.UserAgent = InstagramUserAgent
	}
}

func newInstagram(s *Settings) (bridgev2.NetworkConnector, error) {
	connector := &igconnector.IGConnector{}
	cfg, err := loadDefaults[igconnector.Config](connector)
	if err != nil {
		return nil, err
	}
	if err = cfg.PostProcess(); err != nil {
		return nil, err
	}
	connector.CustomizationObserver = newMetaCustomization("instagram", s)
	return &instagramConnector{IGConnector: connector, logoutIdentity: s.InstagramLogoutIdentity}, nil
}

type instagramConnector struct {
	*igconnector.IGConnector
	logoutIdentity func(context.Context, networkid.UserLoginID) (string, error)
}

func (c *instagramConnector) GetCapabilities() *bridgev2.NetworkGeneralCapabilities {
	return explicitReadCapabilities(c.IGConnector.GetCapabilities())
}

// CanForgetStoppedLogin requires both the active transport and its primary session to be absent.
// A browser login can start its transport asynchronously, so a connection badge is insufficient.
func (c *instagramConnector) CanForgetStoppedLogin(login *bridgev2.UserLogin) bool {
	client, ok := login.Client.(*igconnector.IGClient)
	meta, metaOK := login.Metadata.(*metaid.UserLoginMetadata)
	return ok && client != nil && metaOK && meta != nil && client.LoginMeta == meta && client.Client == nil && meta.Cookies == nil
}

func (c *instagramConnector) LoadUserLogin(ctx context.Context, login *bridgev2.UserLogin) error {
	if c.logoutIdentity != nil {
		identity, err := c.logoutIdentity(ctx, login.ID)
		if err != nil {
			return err
		}
		meta, ok := login.Metadata.(*metaid.UserLoginMetadata)
		if identity != "" && ok && meta.Cookies != nil && (meta.Platform != types.Instagram || meta.IGID != identity) {
			// NewLogin has copied the incoming metadata into the stopped login in memory. Reset it
			// before refusing the load, which prevents both persistence and starting a new client.
			*meta = metaid.UserLoginMetadata{Platform: types.Instagram, IGID: identity}
			return errors.New("Instagram returned a different account for this sign-in")
		}
	}
	return c.IGConnector.LoadUserLogin(ctx, login)
}
