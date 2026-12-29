package api

import (
	"database/sql"
	"testing"
)

// An edit of a pinned phrase that has no text is refused whole: the pin stays, in the list and in
// the store, so the two never differ.
func TestReplyEditPinRefusesEmptyTextAndKeepsThePin(t *testing.T) {
	c, _ := newBareCore(t)
	waitReplies(t, c)
	call(t, c, "replies.pin", map[string]any{"text": "Talk soon"})
	pinned := listReplies(t, c, true)["Talk soon"]
	if pinned.ID == 0 || !pinned.Pinned {
		t.Fatalf("pinned: %+v", pinned)
	}
	storedPin := func() string {
		t.Helper()
		var text string
		err := c.Store.DB.QueryRow(`SELECT pin_text FROM most_reply_group WHERE id = ? AND pinned`, pinned.ID).Scan(&text)
		if err != nil && err != sql.ErrNoRows {
			t.Fatal(err)
		}
		return text
	}
	if got := storedPin(); got != "Talk soon" {
		t.Fatalf("stored pin %q", got)
	}
	for _, text := range []string{"", "   "} {
		if msg := callErr(c, "replies.edit_pin", map[string]any{"group_id": pinned.ID, "text": text}); msg == "" {
			t.Fatalf("an edit to %q was accepted", text)
		}
		if after := listReplies(t, c, true)["Talk soon"]; after.ID != pinned.ID || !after.Pinned {
			t.Fatalf("after a refused edit to %q the list has %+v", text, after)
		}
		if got := storedPin(); got != "Talk soon" {
			t.Fatalf("after a refused edit to %q the stored pin is %q", text, got)
		}
	}
	// A real edit still replaces the phrase.
	call(t, c, "replies.edit_pin", map[string]any{"group_id": pinned.ID, "text": "Talk later"})
	all := listReplies(t, c, true)
	if _, kept := all["Talk soon"]; kept || !all["Talk later"].Pinned {
		t.Fatalf("after an edit: %+v", all)
	}
}
