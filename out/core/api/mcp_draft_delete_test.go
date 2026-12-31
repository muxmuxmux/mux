package api

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/rs/zerolog"

	"most/core/secrets"
	"most/core/store"
	tb "most/core/toolbroker"
)

// A draft database that cannot be written is not reported as a draft that changed.
func TestMCPDeleteDraftTellsAFailedWriteFromAChangedDraft(t *testing.T) {
	f := newMCPFixture(t)
	f.c.cfg.DataDir = t.TempDir()
	f.c.secrets = secrets.NewMemory()
	f.c.log = zerolog.Nop()
	t.Cleanup(f.c.closeMCP)
	raw, _ := json.Marshal(map[string]any{"profile_id": store.GlobalProfile, "draft_id": "1", "expected_revision": 1})
	remove := func(ctx context.Context) tb.ErrorClass {
		t.Helper()
		_, err := f.c.mcpDeleteDraft(ctx, &tb.Call{Source: tb.SourceMCPClient, SessionID: "client", Profile: store.GlobalProfile, Args: raw})
		var failure *tb.Error
		if !errors.As(err, &failure) {
			t.Fatalf("delete = %v", err)
		}
		return failure.Class
	}
	if got := remove(context.Background()); got != tb.ErrStaleReview {
		t.Fatalf("a missing draft = %s", got)
	}
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	if got := remove(stopped); got != tb.ErrTemporarilyUnavailable {
		t.Fatalf("a failed write = %s", got)
	}
}
