package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"most/core/sources/gmail"
	"most/core/sources/gmail/gmailtest"
	"most/core/store"
)

func TestEmailReportUsesTheExactMessageAndOneSpamMove(t *testing.T) {
	t.Run("report selection", func(t *testing.T) { verifyExactReportSpamMove(t, false) })
	t.Run("client requests both actions", func(t *testing.T) { verifyExactReportSpamMove(t, true) })
}

func verifyExactReportSpamMove(t *testing.T, archiveExplicit bool) {
	t.Helper()
	const address, password = "alice@example.com", "example-app-password"
	id := gmail.AccountID(address)
	var posts atomic.Int32
	var wrong atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/selected" || r.Method != "POST" || r.Header.Get("Cookie") != "" {
			wrong.Store(true)
		}
		posts.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	fake := gmailtest.New(t, address, password)
	makeMail := func(name, path string) []byte {
		return []byte("Authentication-Results: mx.google.com; dmarc=pass header.from=example.com\r\n" +
			"From: Bob <bob@example.com>\r\nTo: " + address + "\r\nSubject: " + name + "\r\n" +
			"Message-ID: <" + name + "@example.com>\r\n" +
			"List-Unsubscribe: <" + server.URL + "/" + path + ">\r\n" +
			"List-Unsubscribe-Post: List-Unsubscribe=One-Click\r\n\r\nHello\r\n")
	}
	uid := fake.Add(&gmailtest.Msg{ThrID: 1, Labels: []string{`\Inbox`}, Raw: makeMail("first", "selected")})
	other := fake.Add(&gmailtest.Msg{ThrID: 1, Labels: []string{`\Inbox`}, Raw: makeMail("second", "other")})
	c, _ := newBareCore(t)
	ctx := c.ctx
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: id, Kind: "email", Network: gmail.Network, RemoteName: address}); err != nil {
		t.Fatal(err)
	}
	acc := gmail.New(gmail.Options{AccountID: id, Address: address, Auth: gmail.AppPassword{Username: address, Password: password},
		Store: c.Store, Blobs: c.blobs, Sink: (*sink)(c), Log: c.log, IMAPAddr: fake.Addr(),
		SMTPAddr: "127.0.0.1:1", Plain: true})
	accountCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	c.mu.Lock()
	c.gmail[id] = &gmailHandle{acc: acc, cancel: stop, done: done}
	c.mu.Unlock()
	go func() {
		defer close(done)
		acc.Run(accountCtx)
	}()
	t.Cleanup(func() {
		stop()
		<-done
	})
	c.unsub.http = gmail.NewUnsubscribeClient()
	c.unsub.http.Transport = server.Client().Transport

	var target *store.Item
	waitReady := time.After(8 * time.Second)
	for target == nil {
		select {
		case <-waitReady:
			t.Fatal("fake account did not sync")
		case <-time.After(25 * time.Millisecond):
			account, err := c.Store.GetAccount(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if account != nil && account.State == "CONNECTED" {
				var itemID int64
				_ = c.Store.DB.QueryRowContext(ctx, "SELECT id FROM most_item WHERE json_extract(payload, '$.message_id') = 'first@example.com'").Scan(&itemID)
				target, err = c.Store.GetItem(ctx, itemID)
				if err != nil {
					t.Fatal(err)
				}
			}
		}
	}

	p := emailReportRequest{AccountID: id, ConversationID: target.ConversationID, ItemID: target.ID}
	optionsRaw := call(t, c, "email.report.options", p)
	var options emailReportOptions
	if err := json.Unmarshal(optionsRaw, &options); err != nil {
		t.Fatal(err)
	}
	if !options.Archive || !options.Spam || !options.SpamIncludesArchive || !options.Mute ||
		options.Unsubscribe == nil || options.Unsubscribe.Method != gmail.UnsubOneClick {
		t.Fatal("trusted report options were unavailable")
	}
	if strings.Contains(string(optionsRaw), server.URL) {
		t.Fatal("preview returned an unsubscribe URL")
	}
	p.Actions = []string{"unsubscribe", "mute", "spam"}
	if archiveExplicit {
		p.Actions = append(p.Actions, "archive")
	}
	p.UnsubscribeMethod = gmail.UnsubOneClick
	params, _ := json.Marshal(p)
	if _, err := c.handleEmailReport("email.report.apply", params); err == nil || posts.Load() != 0 || len(fake.Moved()) != 0 {
		t.Fatal("unconfirmed report performed an action")
	}
	p.Confirmed = true
	p.AccountID = gmail.AccountID("other@example.com")
	params, _ = json.Marshal(p)
	if _, err := c.handleEmailReport("email.report.apply", params); err == nil || posts.Load() != 0 || len(fake.Moved()) != 0 {
		t.Fatal("a mismatched account performed an action")
	}
	p.AccountID = id

	var applied struct{ Results []emailReportResult }
	if err := json.Unmarshal(call(t, c, "email.report.apply", p), &applied); err != nil {
		t.Fatal(err)
	}
	if posts.Load() != 1 || wrong.Load() || len(applied.Results) != len(p.Actions) {
		t.Fatal("the selected unsubscribe or report outcomes did not match")
	}
	for _, result := range applied.Results {
		if result.Status != "done" {
			t.Fatalf("%s was not confirmed: %s", result.Action, result.Detail)
		}
		if result.Action == "archive" && (!archiveExplicit || result.Detail != "included in the move to Spam") {
			t.Fatalf("archive outcome should only reflect the overlapping Spam move: %+v", result)
		}
	}
	if moves := fake.Moved(); len(moves) != 1 || moves[0] != fmt.Sprintf("%d [Gmail]/Spam", uid) {
		t.Fatalf("expected exactly one selected message move, got %v", moves)
	}
	adjacent := fake.LabelsOf(other)
	if len(adjacent) == 0 || adjacent[0] != `\Inbox` {
		t.Fatal("report changed another message in the thread")
	}
	conv, err := c.Store.GetConversation(ctx, target.ConversationID)
	if err != nil || conv == nil || !conv.Muted {
		t.Fatal("the selected thread was not muted")
	}
	sender, err := c.Store.UnsubscribedSender(ctx, "bob@example.com")
	if err != nil || sender == nil || sender.Muted {
		t.Fatal("a thread mute turned into a sender rule")
	}
	params, _ = json.Marshal(p)
	if _, err := c.handleEmailReport("email.report.apply", params); err == nil || posts.Load() != 1 || len(fake.Moved()) != 1 {
		t.Fatal("an apply replay started another external action")
	}
}
