package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"most/core/muxai"
	"most/core/secrets"
)

func TestMuxAIEndpointEdit(t *testing.T) {
	c, _ := newBareCore(t)
	const start = "http://old.example.invalid:80/v1"
	const next = "http://new.example.invalid:11434/gateway/v1"
	const oldKey = "sk-old-fixture"
	const newKey = "sk-new-fixture"
	var added muxAIProvider
	if err := json.Unmarshal(call(t, c, "muxai.add_endpoint", map[string]string{
		"base_url": start, "label": "First", "model": "original", "key": oldKey,
	}), &added); err != nil {
		t.Fatal(err)
	}
	call(t, c, "muxai.select", map[string]string{"id": added.ID})
	edit := func(base, action, key string) map[string]string {
		return map[string]string{"id": added.ID, "label": "Edited", "base_url": base,
			"model": "new-model", "key_action": action, "key": key}
	}
	data := call(t, c, "muxai.update_endpoint", edit("http://OLD.example.invalid/v2/", "keep", ""))
	var kept muxAIProvider
	if err := json.Unmarshal(data, &kept); err != nil {
		t.Fatal(err)
	}
	if kept.ID != added.ID || kept.Created != added.Created || !kept.Ready ||
		kept.Label != "Edited" || kept.Model != "new-model" || kept.BaseURL != "http://OLD.example.invalid/v2" {
		t.Fatalf("edited provider = %+v", kept)
	}
	if k, err := c.secrets.Get(added.endpointKey()); err != nil || k != oldKey {
		t.Fatal("same-origin edit lost saved key")
	}
	for _, different := range []string{next, "https://old.example.invalid/v2", "http://old.example.invalid:81/v2"} {
		if msg := muxAICallErr(t, c, "muxai.update_endpoint", edit(different, "keep", "")); !strings.Contains(msg, "replace or remove") {
			t.Fatalf("origin edit = %q", msg)
		}
	}
	if msg := muxAICallErr(t, c, "muxai.update_endpoint", edit(next, "replace", "")); !strings.Contains(msg, "replacement") {
		t.Fatalf("empty replacement = %q", msg)
	}

	adapter, err := c.muxAIEndpoint(kept)
	if err != nil {
		t.Fatal(err)
	}
	// Capture in-flight adapters before rotating the credential and dialing the new origin.
	data = call(t, c, "muxai.update_endpoint", edit(next, "replace", newKey))
	if strings.Contains(string(data), "credential_id") || strings.Contains(string(data), newKey) {
		t.Fatal("provider response returned credential material")
	}
	ps, selection := c.muxAIProviders()
	i := slices.IndexFunc(ps, func(p muxAIProvider) bool { return p.ID == added.ID })
	if i < 0 || selection.ProviderID != added.ID || selection.Model != "new-model" || ps[i].BaseURL != next {
		t.Fatal("edited provider or selection not persisted")
	}
	current := ps[i]
	if current.credentialID == "" {
		t.Fatal("replacement did not rotate the credential reference")
	}
	if _, err := c.secrets.Get(added.endpointKey()); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatal("legacy key was not retired")
	}
	updatedAdapter, err := c.muxAIEndpoint(current)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		p    muxai.Provider
		base string
		auth string
	}{{adapter, kept.BaseURL, ""}, {updatedAdapter, next, "Bearer " + newKey}} {
		p := want.p.(*muxai.ChatCompletions)
		p.Endpoint.Client.Transport = archiveCollectionTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != want.base+"/chat/completions" || r.Header.Get("Authorization") != want.auth {
				t.Errorf("request did not preserve its own origin and credential")
			}
			w := httptest.NewRecorder()
			sseText("new-model", "Fixture")(w)
			return w.Result(), nil
		})
		if err := p.Stream(context.Background(), muxai.Request{Model: "new-model"}, func(muxai.Event) {}); err != nil {
			t.Fatal(err)
		}
	}

	call(t, c, "muxai.update_endpoint", edit("http://third.example.invalid/v1", "remove", ""))
	if _, err := c.secrets.Get(current.endpointKey()); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatal("replacement key was not removed")
	}
	ps, _ = c.muxAIProviders()
	removed := ps[i]
	if removed.ID != added.ID || removed.credentialID == current.credentialID {
		t.Fatal("key removal failed to preserve account identity or retire credential reference")
	}
	if _, err := c.secrets.Get(removed.endpointKey()); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatal("keyless revision resolved a saved key")
	}
	const chatgptID = "muxai:chatgpt-fixture"
	if err := c.muxAIProviderReady(c.ctx, chatgptID, "Fixture ChatGPT"); err != nil {
		t.Fatal(err)
	}
	wrongKind := edit(next, "remove", "")
	wrongKind["id"] = chatgptID
	if msg := muxAICallErr(t, c, "muxai.update_endpoint", wrongKind); !strings.Contains(msg, "no such OpenAI-compatible endpoint") {
		t.Fatalf("ChatGPT provider edit = %q", msg)
	}
}

type recordingMuxAISecrets struct {
	secrets.Store
	written string
}

func (s *recordingMuxAISecrets) Put(key, value string) error {
	s.written = key
	return s.Store.Put(key, value)
}

func TestMuxAIEndpointEditRollsBackKeyOnMetadataFailure(t *testing.T) {
	c, _ := newBareCore(t)
	const original = "http://old.example.invalid/v1"
	var added muxAIProvider
	if err := json.Unmarshal(call(t, c, "muxai.add_endpoint", map[string]string{
		"base_url": original, "model": "old-model", "key": "sk-old-fixture",
	}), &added); err != nil {
		t.Fatal(err)
	}
	s := &recordingMuxAISecrets{Store: c.secrets}
	c.secrets = s
	if _, err := c.Store.DB.ExecContext(c.ctx, `CREATE TRIGGER refuse_provider_update BEFORE UPDATE ON most_meta
		WHEN NEW.key = 'muxai.providers' BEGIN SELECT RAISE(ABORT, 'test provider write rejected'); END`); err != nil {
		t.Fatal(err)
	}
	if msg := muxAICallErr(t, c, "muxai.update_endpoint", map[string]string{
		"id": added.ID, "base_url": "http://new.example.invalid/v1", "model": "new-model",
		"key_action": "replace", "key": "sk-new-fixture",
	}); !strings.Contains(msg, "test provider write rejected") {
		t.Fatalf("write rejection = %q", msg)
	}
	if s.written == "" || s.written == added.endpointKey() {
		t.Fatal("replacement was not staged separately")
	}
	if _, err := s.Get(s.written); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatal("failed edit retained an unused staged key")
	}
	ps, _ := c.muxAIProviders()
	if len(ps) != 1 || ps[0].BaseURL != original || ps[0].Model != "old-model" {
		t.Fatal("failed edit changed provider metadata")
	}
	if k, err := s.Get(ps[0].endpointKey()); err != nil || k != "sk-old-fixture" {
		t.Fatal("failed edit changed the live credential")
	}
}
