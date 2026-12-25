package api

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"most/core/secrets"
)

// Credential references are private provider metadata. An old provider snapshot can only
// resolve its own key, even if a subsequent edit changes the origin and replaces the key.
type muxAIStoredProvider struct {
	muxAIProvider
	CredentialID  string              `json:"credential_id,omitempty"`
	EndpointTrust *muxAIEndpointTrust `json:"endpoint_trust,omitempty"`
}

func (p muxAIProvider) endpointKey() string {
	if p.credentialID != "" {
		return endpointSecretKey(p.credentialID)
	}
	return endpointSecretKey(p.ID)
}

func (c *Core) retireMuxAIEndpointKey(p muxAIProvider) {
	if err := c.secrets.Delete(p.endpointKey()); err != nil {
		c.log.Warn().Msg("Could not clean up a superseded Mux AI endpoint key")
	}
}

func sameMuxAIOrigin(a, b *url.URL) bool {
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		if u.Scheme == "https" {
			return "443"
		}
		return "80"
	}
	return a.Scheme == b.Scheme && strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}

func muxAIEndpointClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if !sameMuxAIOrigin(via[0].URL, req.URL) {
			return http.ErrUseLastResponse
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}}
}

func (c *Core) updateMuxAIEndpoint(id, label, rawBase, model, keyAction, key string, cert *muxAIEndpointCertificate) (muxAIProvider, error) {
	base, err := validEndpointURL(rawBase)
	if err != nil {
		return muxAIProvider{}, err
	}
	approved, err := approveMuxAIEndpointCertificate(c.ctx, base, cert)
	if err != nil {
		return muxAIProvider{}, err
	}
	model = strings.TrimSpace(model)
	key = strings.TrimSpace(key)
	switch keyAction {
	case "keep", "remove":
		if key != "" {
			return muxAIProvider{}, errors.New("select Replace to set a new API key")
		}
	case "replace":
		if key == "" {
			return muxAIProvider{}, errors.New("enter a replacement API key")
		}
	default:
		return muxAIProvider{}, errors.New("choose whether to keep, replace or remove the API key")
	}

	u, _ := url.Parse(base)
	c.muxai.providersMu.Lock()
	defer c.muxai.providersMu.Unlock()
	ps, _, err := c.muxAIProvidersForEditLocked()
	if err != nil {
		return muxAIProvider{}, err
	}
	i := slices.IndexFunc(ps, func(p muxAIProvider) bool { return p.ID == id && p.Kind == "endpoint" })
	if i < 0 {
		return muxAIProvider{}, errors.New("no such OpenAI-compatible endpoint")
	}
	old := ps[i]
	previous, parseErr := url.Parse(old.BaseURL)
	originChanged := parseErr != nil || !sameMuxAIOrigin(previous, u)
	rotate := keyAction != "keep" || originChanged
	if keyAction == "keep" && (originChanged || u.Host == "api.openai.com") {
		key, err = c.secrets.Get(old.endpointKey())
		if errors.Is(err, secrets.ErrNotFound) {
			key = ""
		} else if err != nil {
			return muxAIProvider{}, errors.New("the saved API key is unavailable")
		}
	}
	if u.Host == "api.openai.com" && key == "" {
		return muxAIProvider{}, errors.New("enter your OpenAI API key")
	}
	updated := old
	updated.BaseURL = base
	if originChanged {
		updated.endpointTrust = nil
	}
	if approved != nil {
		if !muxAIEndpointReplacementMatches(updated.endpointTrust, cert) {
			return muxAIProvider{}, errMuxAICertificateChanged
		}
		updated.endpointTrust = approved
	}
	updated.Label = strings.TrimSpace(label)
	if updated.Label == "" {
		updated.Label = u.Hostname()
	}
	if model != "" {
		updated.Model = model
	}
	if rotate {
		// Remove also gets a fresh reference so it cannot fall back to a legacy key.
		updated.credentialID = newMuxAIProviderID()
	}
	if rotate && key != "" {
		if err := c.secrets.Put(updated.endpointKey(), key); err != nil {
			return muxAIProvider{}, err
		}
	}
	ps[i] = updated
	if err := c.saveMuxAIProviders(ps); err != nil {
		if rotate && key != "" {
			c.retireMuxAIEndpointKey(updated)
		}
		return muxAIProvider{}, err
	}
	if rotate {
		c.retireMuxAIEndpointKey(old)
	}
	return updated, nil
}

func (c *Core) muxAIEndpointDraft(id, base, keyAction, key string) (string, *muxAIEndpointTrust, error) {
	if id == "" {
		return strings.TrimSpace(key), nil, nil
	}
	c.muxai.providersMu.Lock()
	defer c.muxai.providersMu.Unlock()
	ps, _ := c.muxAIProvidersLocked()
	i := slices.IndexFunc(ps, func(p muxAIProvider) bool { return p.ID == id && p.Kind == "endpoint" })
	if i < 0 {
		return "", nil, errors.New("no such OpenAI-compatible endpoint")
	}
	p := ps[i]
	trust := p.endpointTrust
	if origin, _ := muxAIHTTPSOrigin(base); trust != nil && origin != trust.Origin {
		trust = nil
	}
	switch keyAction {
	case "keep":
		key, err := c.secrets.Get(p.endpointKey())
		if errors.Is(err, secrets.ErrNotFound) {
			return "", trust, nil
		}
		if err != nil {
			return "", nil, errors.New("the saved API key is unavailable")
		}
		return key, trust, nil
	case "replace":
		if replacement := strings.TrimSpace(key); replacement != "" {
			return replacement, trust, nil
		}
		return "", nil, errors.New("enter a replacement API key")
	case "remove":
		return "", trust, nil
	default:
		return "", nil, errors.New("choose whether to keep, replace or remove the API key")
	}
}

func (c *Core) removeMuxAIProvider(id string) ([]muxAIProvider, error) {
	c.muxai.providersMu.Lock()
	defer c.muxai.providersMu.Unlock()
	ps, _, err := c.muxAIProvidersForEditLocked()
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(ps, func(p muxAIProvider) bool { return p.ID == id })
	if i < 0 {
		return nil, errors.New("no such mux assistant account")
	}
	removed := ps[i]
	ps = slices.Delete(ps, i, i+1)
	if err := c.saveMuxAIProviders(ps); err != nil {
		return nil, err
	}
	if removed.Kind == "endpoint" {
		c.retireMuxAIEndpointKey(removed)
	}
	return ps, nil
}
