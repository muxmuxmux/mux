package api

import (
	"encoding/json"
	"testing"

	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/localmx"
	"most/core/store"
)

// TestBlastSaveKeepsSavedRoutesOfMembersThatStay: saving a Blast again matches each member with
// its saved row, so a member sent without a route choice keeps the route saved for it, whatever
// the order of the members, and an explicit choice of no route clears it.
func TestBlastSaveKeepsSavedRoutesOfMembersThatStay(t *testing.T) {
	c, _ := newBareCore(t)
	alice := broadcastPerson(t, c, "Alice Adams", "alice-fixture", true)
	bob := broadcastPerson(t, c, "Bob Bailey", "bob-fixture", true)
	room := func(name string) string {
		return string(localmx.RoomIDFor("whatsapp", networkid.PortalKey{ID: networkid.PortalID(name), Receiver: "1"}))
	}
	chats := map[int64]int64{}
	for _, personID := range []int64{alice, bob} {
		cvs, _, err := c.Store.PersonConversations(c.ctx, personID)
		if err != nil || len(cvs) != 1 {
			t.Fatalf("fixture channel: %v", err)
		}
		if _, err = c.Store.DB.ExecContext(c.ctx, `UPDATE most_conversation SET native_id = ? WHERE id = ?`, room(cvs[0].NativeID), cvs[0].ID); err != nil {
			t.Fatal(err)
		}
		chats[personID] = cvs[0].ID
	}
	group := groupConversation(t, c, room("friday"), "Book club")
	aliceThread, bobThread, groupThread := store.PersonThreadID(alice), store.PersonThreadID(bob), store.ConversationThreadID(group)

	save := func(params map[string]any) map[string]int64 {
		t.Helper()
		var g blastGroup
		if err := json.Unmarshal(call(t, c, "blast.save", params), &g); err != nil {
			t.Fatal(err)
		}
		preferred := map[string]int64{"id": g.ID}
		for _, member := range g.Members {
			preferred[member.ThreadID] = member.PreferredConversationID
		}
		return preferred
	}
	saved := save(map[string]any{"name": "Friday", "members": []map[string]any{
		{"thread_id": aliceThread, "conversation_id": chats[alice]}, {"thread_id": bobThread},
		{"thread_id": groupThread, "conversation_id": group}}})
	if len(saved) != 4 || saved[aliceThread] != chats[alice] || saved[bobThread] != 0 || saved[groupThread] != group {
		t.Fatalf("saved routes: %v", saved)
	}

	// The same members in another order and without a route choice keep their saved routes.
	kept := save(map[string]any{"id": saved["id"], "name": "Friday", "members": []map[string]any{
		{"thread_id": groupThread}, {"thread_id": bobThread}, {"thread_id": aliceThread}}})
	if len(kept) != 4 || kept[aliceThread] != chats[alice] || kept[bobThread] != 0 || kept[groupThread] != group {
		t.Fatalf("routes after saving again: %v", kept)
	}

	// An explicit choice of no route clears only that member's saved route.
	cleared := save(map[string]any{"id": saved["id"], "name": "Friday", "members": []map[string]any{
		{"thread_id": aliceThread, "conversation_id": 0}, {"thread_id": groupThread}}})
	if len(cleared) != 3 || cleared[aliceThread] != 0 || cleared[groupThread] != group {
		t.Fatalf("routes after clearing one: %v", cleared)
	}
}
