package api

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/localmx"
	"most/core/portablebackup"
	"most/core/secrets"
	"most/core/store"
)

// TestBlastPreviewLifetimeCountsSleep: Go's monotonic clock stops while the device sleeps, and two
// readings that both carry one are compared on it. A preview's deadline is therefore kept as a
// wall-clock time, so a preview made before a long sleep asks for a new one afterwards
// (outbound.md "Saved Blast groups", Preview).
func TestBlastPreviewLifetimeCountsSleep(t *testing.T) {
	c, _ := newBareCore(t)
	alice := broadcastPerson(t, c, "Alice Adams", "alice-fixture", true)
	cvs, _, err := c.Store.PersonConversations(c.ctx, alice)
	if err != nil || len(cvs) != 1 {
		t.Fatalf("fixture channel: %v", err)
	}
	room := string(localmx.RoomIDFor("whatsapp", networkid.PortalKey{ID: networkid.PortalID(cvs[0].NativeID), Receiver: "1"}))
	if _, err = c.Store.DB.ExecContext(c.ctx, `UPDATE most_conversation SET native_id = ? WHERE id = ?`, room, cvs[0].ID); err != nil {
		t.Fatal(err)
	}
	var g blastGroup
	members := []map[string]any{{"thread_id": store.PersonThreadID(alice)}}
	if err = json.Unmarshal(call(t, c, "blast.save", map[string]any{"name": "Friday", "members": members}), &g); err != nil {
		t.Fatal(err)
	}
	var preview blastPreview
	if err = json.Unmarshal(call(t, c, "blast.preview", map[string]any{"id": g.ID, "body": "Hello"}), &preview); err != nil {
		t.Fatal(err)
	}
	if !preview.CanSend || preview.ReviewID == "" {
		t.Fatalf("missing valid review: %+v", preview)
	}
	c.blastReviews.mu.Lock()
	review := c.blastReviews.reviews[preview.ReviewID]
	deadline := review.expiresAt
	// The wall clock passed the deadline while the device slept.
	review.expiresAt = time.Now().Round(0).Add(-time.Second)
	c.blastReviews.mu.Unlock()
	if !batteryWallOnly(deadline) {
		t.Fatal("the preview's deadline is kept on the monotonic clock")
	}
	if left := time.Until(deadline); left > blastReviewLifetime || left < blastReviewLifetime-time.Minute {
		t.Fatalf("the preview can be sent for %v, want %v", left, blastReviewLifetime)
	}
	params := map[string]any{"id": g.ID, "review_id": preview.ReviewID}
	if got := callErr(c, "blast.send", params); got != "the review expired; preview the Blast again" {
		t.Fatalf("send after the deadline: %q", got)
	}
	if queued, err := c.Store.QueuedRecipients(c.ctx); err != nil || len(queued) != 0 {
		t.Fatalf("an expired preview queued %d sends, %v", len(queued), err)
	}
}

// TestArchiveReviewLifetimeCountsSleep: an import review's 30 minutes are wall-clock time too
// (data-exports.md "Import"), and the next archive call discards a review that is past them.
func TestArchiveReviewLifetimeCountsSleep(t *testing.T) {
	source, _ := newBareCore(t)
	source.secrets = secrets.NewMemory()
	target, _ := newBareCore(t)
	target.secrets = secrets.NewMemory()
	ctx := context.Background()
	if err := source.Store.UpsertAccount(ctx, &store.Account{ID: "whatsapp:fixture", Network: "whatsapp", Kind: "chat", LoginID: "fixture-account"}); err != nil {
		t.Fatal(err)
	}
	if _, err := source.Store.DB.Exec(`INSERT INTO most_person(id,display_name) VALUES(42,'Alice Example');
		INSERT INTO most_identity(id,network,native_id,display_name) VALUES(43,'email','alice@example.com','Alice Example');
		INSERT INTO most_person_identity(person_id,identity_id,source) VALUES(42,43,'fixture')`); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "fixture.mux")
	call(t, source, "archive.current.export", map[string]any{"path": path})
	var key struct {
		Key string `json:"encryption_key"`
	}
	if err := json.Unmarshal(call(t, source, "archive.key.reveal", nil), &key); err != nil || key.Key == "" {
		t.Fatal("missing explicit reveal result", err)
	}
	profile, err := target.Store.CreateProfile(ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = target.Store.SetPref(ctx, "", "profile.active", profile.ID); err != nil {
		t.Fatal(err)
	}
	selection := portablebackup.UnifiedSelection{Categories: []string{"contacts"}}
	var preview archiveTransferPreview
	params := archiveTransferParams{Path: path, Key: key.Key, Selection: selection, ProfileID: profile.ID}
	if err = json.Unmarshal(call(t, target, "archive.current.preview", params), &preview); err != nil || preview.Token == "" {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	target.archiveMu.Lock()
	review := target.archiveReviews[preview.Token]
	deadline := review.expires
	// The wall clock passed the deadline while the device slept.
	review.expires = time.Now().Round(0).Add(-time.Second)
	target.archiveMu.Unlock()
	if !batteryWallOnly(deadline) {
		t.Fatal("the review's deadline is kept on the monotonic clock")
	}
	if left := time.Until(deadline); left > 30*time.Minute || left < 29*time.Minute {
		t.Fatalf("the review stays valid for %v, want 30 minutes", left)
	}
	apply := archiveTransferParams{Token: preview.Token, SHA256: preview.SHA256, ProfileID: preview.ProfileID, Selection: preview.Selection}
	if got := callErr(target, "archive.current.apply", apply); got != errArchiveReviewExpired.Error() {
		t.Fatalf("apply after the deadline: %q", got)
	}
}
