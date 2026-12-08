package api

import (
	"errors"
	"net/url"
	"slices"
	"strings"
)

// Credential references are private provider metadata. An old provider snapshot can only
// resolve its own key, even if a subsequent edit changes the origin and replaces the key.
type muxAIStoredProvider struct {
	muxAIProvider
	CredentialID string `json:"credential_id,omitempty"`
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

func (c *Core) updateMuxAIEndpoint(id, label, rawBase, model, keyAction, key string) (muxAIProvider, error) {
	base, err := validEndpointURL(rawBase)
	if err != nil {
		return muxAIProvider{}, err
	}
	model = strings.TrimSpace(model)
	if model == "" {
		return muxAIProvider{}, errors.New("choose a model")
	}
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
	ps, _ := c.muxAIProvidersLocked()
	i := slices.IndexFunc(ps, func(p muxAIProvider) bool { return p.ID == id && p.Kind == "endpoint" })
	if i < 0 {
		return muxAIProvider{}, errors.New("no such OpenAI-compatible endpoint")
	}
	old := ps[i]
	previous, parseErr := url.Parse(old.BaseURL)
	if keyAction == "keep" && (parseErr != nil || !sameMuxAIOrigin(previous, u)) {
		return muxAIProvider{}, errors.New("replace or remove the API key when changing the endpoint’s scheme, host or port")
	}
	if keyAction == "remove" && u.Host == "api.openai.com" {
		return muxAIProvider{}, errors.New("enter your OpenAI API key")
	}
	updated := old
	updated.BaseURL = base
	updated.Label = strings.TrimSpace(label)
	if updated.Label == "" {
		updated.Label = u.Hostname()
	}
	updated.Model = model
	if keyAction != "keep" {
		// Remove also gets a fresh reference so it cannot fall back to a legacy key.
		updated.credentialID = newMuxAIProviderID()
	}
	if keyAction == "replace" {
		if err := c.secrets.Put(updated.endpointKey(), key); err != nil {
			return muxAIProvider{}, err
		}
	}
	ps[i] = updated
	if err := c.saveMuxAIProviders(ps); err != nil {
		if keyAction == "replace" {
			c.retireMuxAIEndpointKey(updated)
		}
		return muxAIProvider{}, err
	}
	if keyAction != "keep" {
		c.retireMuxAIEndpointKey(old)
	}
	return updated, nil
}

func (c *Core) removeMuxAIProvider(id string) ([]muxAIProvider, error) {
	c.muxai.providersMu.Lock()
	defer c.muxai.providersMu.Unlock()
	ps, _ := c.muxAIProvidersLocked()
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
