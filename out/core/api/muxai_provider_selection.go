package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"most/core/muxai"
	"most/core/store"
)

var errMuxAISelectProvider = errors.New("choose a provider in Settings → Mux AI → Accounts and models")

// This compatibility path is only used by ordinary chat and its display state.
func legacyMuxAIHostedProvider(ps []muxAIProvider, selection muxAISelection) muxAIProvider {
	if selection.ProviderID == "" && selection.Revision == "" {
		for _, p := range ps {
			if p.Ready && (p.Kind == "endpoint" || p.Kind == "chatgpt") {
				return p
			}
		}
	}
	return muxAIProvider{}
}

func readMuxAIProviderConfig(ctx context.Context, reader *store.Store) ([]muxAIProvider, muxAISelection, error) {
	var ps []muxAIProvider
	raw, err := reader.Meta(ctx, muxAIProvidersMeta)
	if err != nil {
		return nil, muxAISelection{}, err
	}
	if raw != "" {
		var stored []muxAIStoredProvider
		if err := json.Unmarshal([]byte(raw), &stored); err != nil {
			return nil, muxAISelection{}, err
		}
		for _, p := range stored {
			p.muxAIProvider.credentialID = p.CredentialID
			p.muxAIProvider.endpointTrust = p.EndpointTrust
			ps = append(ps, p.muxAIProvider)
		}
	}
	var sel muxAISelection
	raw, err = reader.Meta(ctx, muxAISelectedMeta)
	if err == nil && raw != "" {
		err = json.Unmarshal([]byte(raw), &sel)
	}
	return ps, sel, err
}

// exactMuxAISelectedProvider reads the stored route, including through a caller's policy
// snapshot. It performs no network access, model discovery or selection migration.
func exactMuxAISelectedProvider(ctx context.Context, reader *store.Store) (muxAIProvider, muxAISelection, error) {
	ps, sel, err := readMuxAIProviderConfig(ctx, reader)
	if err != nil {
		return muxAIProvider{}, sel, err
	}
	if sel.ProviderID == muxAIGraniteID {
		p := muxAIGraniteIdentity()
		sel.Model = p.Model
		return p, sel, nil
	}
	for _, p := range ps {
		if p.ID == sel.ProviderID && p.ID != "" && p.Ready {
			if legacy := strings.TrimSpace(sel.Model); legacy != "" {
				p.Model = legacy
			}
			sel.Model = p.Model
			return p, sel, nil
		}
	}
	return muxAIProvider{}, sel, errMuxAISelectProvider
}

func (c *Core) selectMuxAIProvider(id, model string) error {
	if id == muxAIGraniteID {
		if model != "" && model != string(AnalyzerModelGranite33) {
			return errors.New("Granite uses its fixed on-device model")
		}
		if !c.muxAIGraniteInstalled() {
			return errMuxAIGraniteDownloadRequired
		}
	}
	c.muxai.providersMu.Lock()
	err := c.selectMuxAIProviderLocked(id, model)
	c.muxai.providersMu.Unlock()
	if err == nil {
		c.publishNetwork(muxai.Network)
	}
	return err
}

func (c *Core) selectMuxAIProviderLocked(id, model string) error {
	ps, sel, err := c.muxAIProvidersForEditLocked()
	if err != nil {
		return err
	}
	if id != muxAIGraniteID {
		i := slices.IndexFunc(ps, func(x muxAIProvider) bool { return x.ID == id && x.Ready })
		if i < 0 {
			return errors.New("no such mux assistant account")
		}
		if model != "" && model != ps[i].Model {
			ps[i].Model = model
		} else if sel.ProviderID == id && sel.Revision != "" {
			return nil
		}
	} else if sel.ProviderID == id {
		return nil
	}
	return c.writeMuxAISelection(ps, id)
}

func (c *Core) writeMuxAISelection(ps []muxAIProvider, id string) error {
	var revision [16]byte
	if _, err := rand.Read(revision[:]); err != nil {
		return err
	}
	raw, _ := json.Marshal(muxAISelection{ProviderID: id, Revision: hex.EncodeToString(revision[:])})
	return c.Store.SaveMuxAIProviderSelection(c.ctx, encodeMuxAIProviders(ps), string(raw))
}

func sameMuxAIProviderRoute(a, b muxAIProvider) bool {
	if a.Kind != b.Kind || a.BaseURL != b.BaseURL || a.Model != b.Model || a.Ready != b.Ready || a.credentialID != b.credentialID {
		return false
	}
	if a.endpointTrust == nil || b.endpointTrust == nil {
		return a.endpointTrust == b.endpointTrust
	}
	return a.endpointTrust.Origin == b.endpointTrust.Origin && bytes.Equal(a.endpointTrust.DER, b.endpointTrust.DER)
}
