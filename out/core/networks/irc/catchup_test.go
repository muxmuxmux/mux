package irc

import (
	"context"
	"fmt"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/bridgev2/status"

	"most/core/store"
)

// TestCatchUpReadsEveryPage catches a channel up over a gap of 230 messages from a server that
// hands out at most 100 at a time: every one arrives once, also those of the millisecond a page
// ends in. Scrolling up goes on past a full page with a line that is not a message.
func TestCatchUpReadsEveryPage(t *testing.T) {
	ctx := context.Background()
	e := startEnv(t, false)
	e.fake.locked(func() { delete(e.fake.caps, "sasl") })
	e.fake.addHistory("#most", fakeLine{ts: time.Now().Add(-2 * time.Hour), source: "alice!a@example.net", cmd: "PRIVMSG", params: []string{"#most", "earlier"}})
	ul, err := e.login(t, FlowServer, map[string]string{FieldHost: "", FieldTLS: OptPlain, FieldNick: "frank", FieldAuth: OptNone, FieldChannels: "most"}, "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "connected", func() bool { return e.state(t, ul) == status.StateConnected })
	// The channel's own first history request is over once its message is stored: two at a time would
	// take each other's answers.
	e.waitItem(t, e.conversation(t, ul.ID, "#most"), "the first history", func(it *store.Item) bool { return it.Summary == "earlier" })
	portal, err := e.br.GetExistingPortalByKey(ctx, networkid.PortalKey{ID: "#most", Receiver: ul.ID})
	if err != nil || portal == nil {
		t.Fatal("no channel portal", err)
	}

	const gap = 230
	start := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	for i := range gap {
		at := start.Add(time.Duration(i+1) * time.Second)
		if i == 100 {
			at = start.Add(100 * time.Second) // the same millisecond as the last line of the first page
		}
		text := fmt.Sprint("message ", i)
		if i == 200 {
			text = "\x01VERSION\x01"
		}
		e.fake.addHistory("#most", fakeLine{ts: at, msgid: fmt.Sprint("m", i), source: "alice!a@example.net", cmd: "PRIVMSG", params: []string{"#most", text}})
	}
	c := ul.Client.(*IRCClient)
	resp, err := c.FetchMessages(ctx, bridgev2.FetchMessagesParams{
		Portal: portal, AnchorMessage: &database.Message{ID: "anchor", Timestamp: start}, Forward: true, Count: 500,
	})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[networkid.MessageID]int{}
	for _, m := range resp.Messages {
		seen[m.ID]++
	}
	if len(resp.Messages) != gap-1 || len(seen) != gap-1 || seen["m100"] != 1 || seen["m229"] != 1 {
		t.Fatalf("caught up %d messages, %d different, of %d", len(resp.Messages), len(seen), gap-1)
	}

	older, err := c.FetchMessages(ctx, bridgev2.FetchMessagesParams{
		Portal: portal, Cursor: networkid.PaginationCursor("timestamp=" + serverTime(start.Add(time.Hour))), Count: 50,
	})
	if err != nil || !older.HasMore || len(older.Messages) != 49 {
		t.Fatalf("a page with a line that is not a message: %d messages, more=%v, %v", len(older.Messages), older != nil && older.HasMore, err)
	}
}

// Scrolling back keeps the messages of the millisecond a page begins in, and still gets past it.
func TestScrollBackKeepsTheMillisecondOfAPageBoundary(t *testing.T) {
	ctx := context.Background()
	e := startEnv(t, false)
	e.fake.locked(func() { delete(e.fake.caps, "sasl") })
	at := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	for i, ts := range []time.Time{at.Add(-time.Second), at, at, at.Add(time.Second)} {
		e.fake.addHistory("#most", fakeLine{ts: ts, msgid: fmt.Sprint("m", i), source: "alice!a@example.net", cmd: "PRIVMSG", params: []string{"#most", fmt.Sprint("message ", i)}})
	}
	ul, err := e.login(t, FlowServer, map[string]string{FieldHost: "", FieldTLS: OptPlain, FieldNick: "frank", FieldAuth: OptNone, FieldChannels: "most"}, "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "connected", func() bool { return e.state(t, ul) == status.StateConnected })
	e.waitItem(t, e.conversation(t, ul.ID, "#most"), "the first history", func(it *store.Item) bool { return it.Summary == "message 3" })
	portal, err := e.br.GetExistingPortalByKey(ctx, networkid.PortalKey{ID: "#most", Receiver: ul.ID})
	if err != nil || portal == nil {
		t.Fatal("no channel portal", err)
	}
	c := ul.Client.(*IRCClient)
	cursor := networkid.PaginationCursor("timestamp=" + serverTime(at.Add(time.Minute)))
	seen := map[networkid.MessageID]bool{}
	for page := 0; len(seen) < 4; page++ {
		resp, err := c.FetchMessages(ctx, bridgev2.FetchMessagesParams{Portal: portal, Cursor: cursor, Count: 2})
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range resp.Messages {
			seen[m.ID] = true
		}
		cursor = resp.Cursor
		if page == 4 || !resp.HasMore {
			break
		}
	}
	if len(seen) != 4 {
		t.Fatalf("scrolled back over %v, want all four messages", seen)
	}

	// A page whose messages are all stored brings none of them again.
	again, err := c.FetchMessages(ctx, bridgev2.FetchMessagesParams{
		Portal: portal, AnchorMessage: &database.Message{ID: "m1", Timestamp: at}, Count: 50,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range again.Messages {
		if m.ID != "m0" {
			t.Fatalf("read the stored %s again", m.ID)
		}
	}
}
