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
	"time"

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
	if msg := muxAICallErr(t, c, "muxai.update_endpoint", edit("http://:11434/v1", "keep", "")); !strings.Contains(msg, "base URL") {
		t.Fatalf("malformed URL edit = %q", msg)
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

func TestMuxAIEndpointKeepAcrossOriginsAndOptionalModel(t *testing.T) {
	c, _ := newBareCore(t)
	const key = "synthetic-key"
	const original = "http://old.example.invalid/v1"
	const target = "http://new.example.invalid:11434/gateway/v1"
	var added muxAIProvider
	if err := json.Unmarshal(call(t, c, "muxai.add_endpoint", map[string]string{
		"base_url": original, "key": key,
	}), &added); err != nil || added.Model != "" || !added.Ready {
		t.Fatalf("model-free setup: %+v, %v", added, err)
	}
	call(t, c, "muxai.select", map[string]string{"id": added.ID})
	if _, _, _, err := c.muxAISelected(); err == nil || !strings.Contains(err.Error(), "Accounts and models") {
		t.Fatalf("missing model should block a turn with actionable feedback: %v", err)
	}
	call(t, c, "muxai.set_model", map[string]string{"id": added.ID, "model": "fixture-model"})
	old, oldAdapter, _, err := c.muxAISelected()
	if err != nil {
		t.Fatal(err)
	}
	response := call(t, c, "muxai.update_endpoint", map[string]string{
		"id": added.ID, "base_url": target, "model": " ", "key_action": "keep",
	})
	if strings.Contains(string(response), key) || strings.Contains(string(response), "credential_id") {
		t.Fatal("save returned private credential material")
	}
	current, newAdapter, model, err := c.muxAISelected()
	if err != nil || current.ID != added.ID || current.BaseURL != target || model != "fixture-model" {
		t.Fatalf("updated selection: %+v, %q, %v", current, model, err)
	}
	if current.endpointKey() == old.endpointKey() {
		t.Fatal("origin change reused the previous credential reference")
	}
	oldToken, err := oldAdapter.(*muxai.ChatCompletions).Endpoint.Token(c.ctx)
	if err != nil || oldToken != "" {
		t.Fatal("old adapter retained access to the moved credential")
	}
	newToken, err := newAdapter.(*muxai.ChatCompletions).Endpoint.Token(c.ctx)
	if err != nil || newToken != key {
		t.Fatal("new adapter did not retain the saved credential")
	}
}

func TestMuxAIEndpointDoesNotFollowCrossOriginRedirect(t *testing.T) {
	for _, redirected := range []string{"http://other.example.invalid/v1", "http://fixture.example.invalid:8124/v1", "https://fixture.example.invalid:8123/v1"} {
		client := muxAIEndpointClient(time.Second)
		calls := 0
		client.Transport = archiveCollectionTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			w := httptest.NewRecorder()
			w.Header().Set("Location", redirected)
			w.WriteHeader(http.StatusTemporaryRedirect)
			return w.Result(), nil
		})
		req, err := http.NewRequestWithContext(context.Background(), "GET", "http://fixture.example.invalid:8123/models", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer synthetic")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if calls != 1 || resp.StatusCode != http.StatusTemporaryRedirect {
			t.Fatalf("cross-origin redirect resulted in %d requests", calls)
		}
	}
}
