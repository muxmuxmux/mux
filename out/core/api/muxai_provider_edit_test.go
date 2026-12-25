package api

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"most/core/store"
)

// TestMuxAIProviderEditsKeepTheListWhenItsReadFails pins that an edit which cannot read the stored
// provider list reports the failure and saves nothing, so the providers it could not read stay.
func TestMuxAIProviderEditsKeepTheListWhenItsReadFails(t *testing.T) {
	c, _ := newBareCore(t)
	add := func(label, base string) muxAIProvider {
		t.Helper()
		var p muxAIProvider
		params := map[string]string{"label": label, "base_url": base, "model": "m1", "key": "sk-test"}
		if err := json.Unmarshal(call(t, c, "muxai.add_endpoint", params), &p); err != nil || p.ID == "" {
			t.Fatalf("add %s: %+v, %v", label, p, err)
		}
		return p
	}
	first := add("First", "http://first.example.com/v1")
	second := add("Second", "http://second.example.com/v1")
	const chatgptID = "muxai:00000000000000aa"
	if err := c.muxAIProviderReady(c.ctx, chatgptID, "alice@example.com"); err != nil {
		t.Fatal(err)
	}
	stored := func() string {
		t.Helper()
		providers, err := c.Store.Meta(c.ctx, muxAIProvidersMeta)
		if err != nil {
			t.Fatal(err)
		}
		selection, err := c.Store.Meta(c.ctx, muxAISelectedMeta)
		if err != nil {
			t.Fatal(err)
		}
		return providers + "\n" + selection
	}
	want := stored()

	// The edit's own read fails while the store itself stays readable, as with a busy database.
	readErr := errors.New("database is locked")
	var failing atomic.Bool
	previous := muxAIProviderConfigRead
	muxAIProviderConfigRead = func(ctx context.Context, reader *store.Store) ([]muxAIProvider, muxAISelection, error) {
		if failing.Load() {
			return nil, muxAISelection{}, readErr
		}
		return previous(ctx, reader)
	}
	t.Cleanup(func() { muxAIProviderConfigRead = previous })

	edits := []struct {
		name string
		run  func() error
	}{
		{"default model", func() error { c.setMuxAIProviderModel(chatgptID, "gpt-test"); return readErr }},
		{"set model", func() error { return c.setMuxAIModel(first.ID, "m9") }},
		{"select", func() error { return c.selectMuxAIProvider(second.ID, "") }},
		{"update endpoint", func() error {
			_, err := c.updateMuxAIEndpoint(first.ID, "Renamed", first.BaseURL, "m9", "keep", "", nil)
			return err
		}},
		{"remove", func() error { _, err := c.removeMuxAIProvider(second.ID); return err }},
		{"sign-in", func() error {
			return c.muxAIProviderReadyForGrant(c.ctx, "muxai:00000000000000bb", "bob@example.com", "grant-b")
		}},
		{"add endpoint", func() error {
			raw, _ := json.Marshal(map[string]any{"method": "muxai.add_endpoint", "params": map[string]string{
				"label": "Third", "base_url": "http://third.example.com/v1", "model": "m1", "key": "sk-test"}})
			var resp struct {
				OK bool `json:"ok"`
			}
			if err := json.Unmarshal(c.Call(raw), &resp); err != nil {
				return err
			}
			if resp.OK {
				return nil
			}
			return readErr
		}},
	}
	for _, edit := range edits {
		failing.Store(true)
		err := edit.run()
		failing.Store(false)
		if !errors.Is(err, readErr) {
			t.Errorf("%s: err = %v, want the failed read", edit.name, err)
		}
		if got := stored(); got != want {
			t.Fatalf("%s saved a list after its read failed:\n got %s\nwant %s", edit.name, got, want)
		}
	}

	// The same edit saves once the list reads again.
	if err := c.setMuxAIModel(first.ID, "m9"); err != nil {
		t.Fatal(err)
	}
	ps, _ := c.muxAIProviders()
	if len(ps) != 3 || ps[0].ID != first.ID || ps[0].Model != "m9" || ps[1].ID != second.ID || ps[2].ID != chatgptID {
		t.Fatalf("providers after a readable edit = %+v", ps)
	}
}
