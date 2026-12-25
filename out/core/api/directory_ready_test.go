package api

import (
	"strings"
	"testing"
	"time"

	"most/core/store"
)

// A directory step waits while the user is writing on its account (directory.md, Rate limits), and
// the check reads the newest items of the account's conversations, not every item it has.
func TestDirectoryReadyWaitsForRecentSends(t *testing.T) {
	c, _ := newBareCore(t)
	const alice, bob = "whatsapp:alice", "whatsapp:bob"
	add := func(account, native string, age time.Duration, fromMe bool, relation string) {
		t.Helper()
		conv, _, err := c.Store.EnsureConversation(c.ctx, "!chat-"+account+":most.local", account, "dm")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = c.Store.InsertItem(c.ctx, &store.Item{AccountID: account, ConversationID: conv, Kind: "message", NativeID: native,
			TS: time.Now().Add(-age).UnixMilli(), FromMe: fromMe, RelationType: relation}, false); err != nil {
			t.Fatal(err)
		}
	}
	for _, account := range []string{alice, bob} {
		if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: account, Kind: "chat", Network: "whatsapp"}); err != nil {
			t.Fatal(err)
		}
		c.noteConnected(account, true)
		if c.directoryReady(account) {
			t.Fatalf("%s is ready right after it connected", account)
		}
		c.dir.mu.Lock()
		c.dir.connectedSince[account] = time.Now().Add(-time.Hour)
		c.dir.mu.Unlock()
	}
	add(alice, "$old", 10*time.Minute, true, "")
	add(alice, "$received", 0, false, "")
	if !c.directoryReady(alice) || !c.directoryReady(bob) {
		t.Fatal("an old message sent, or one received, held the directory back")
	}
	add(bob, "$reacted", 0, true, "reaction")
	if c.directoryReady(bob) || !c.directoryReady(alice) {
		t.Fatal("what was just sent on one account must hold back that account, and only it")
	}

	rows, err := c.Store.DB.QueryContext(c.ctx, "EXPLAIN QUERY PLAN "+directoryRecentSendSQL, alice, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err = rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(detail + "\n")
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.String(), "most_item_conversation_ts_idx (conversation_id=? AND ts>?)") {
		t.Fatalf("the check reads more than the newest items:\n%s", plan.String())
	}
}
