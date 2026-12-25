package api

import (
	"testing"

	"most/core/store"
)

// peopleReadsHoldWriter opens a write transaction on the shared pool, as a bridge catching up
// does, and returns its release. The transaction holds the write gate and SQLite's write lock, so
// a read that needs either fails or waits until the release.
func peopleReadsHoldWriter(t *testing.T, c *Core) func() {
	t.Helper()
	tx, err := c.Store.DB.BeginTx(c.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	return func() { _ = tx.Rollback() }
}

// A people picker's search is answered while a writer holds the store (architecture.md "The UI's
// reads"). A number query takes the raw phone lookup, which reads in a snapshot.
func TestPeopleSearchReadsWhileAWriterHoldsTheStore(t *testing.T) {
	c, _ := newBareCore(t)
	profile, err := c.Store.CreateProfile(c.ctx, "Fixture profile", "", "")
	if err != nil {
		t.Fatal(err)
	}
	release := peopleReadsHoldWriter(t, c)
	everywhere := callErr(c, "people.search", map[string]any{"query": "6135550123"})
	scoped := callErr(c, "people.search", map[string]any{"query": "6135550123", "profile_id": profile.ID})
	release()
	if everywhere != "" || scoped != "" {
		t.Fatalf("people.search behind a writer: %q, in a profile: %q", everywhere, scoped)
	}
}

// A person's reply suggestions read their history while a writer holds the store.
func TestPersonReplyHistoryReadsWhileAWriterHoldsTheStore(t *testing.T) {
	c, _ := newBareCore(t)
	person := presencePerson(t, c, "Alice Example", "whatsapp", "fixture-alice")
	release := peopleReadsHoldWriter(t, c)
	out, _, err := c.suggestForPerson(c.ctx, replySettings{Chats: true}, person, store.EverythingProfile)
	release()
	if err != nil || len(out) != 0 {
		t.Fatalf("suggestions behind a writer: %v, %v", out, err)
	}
}
