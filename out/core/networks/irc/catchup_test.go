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
	ul, err := e.login(t, FlowServer, map[string]string{FieldHost: "", FieldTLS: OptPlain, FieldNick: "matus", FieldAuth: OptNone, FieldChannels: "most"}, "")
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
