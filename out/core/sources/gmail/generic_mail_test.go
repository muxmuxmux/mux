package gmail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-imap"
	"github.com/rs/zerolog"

	"most/core/sources/gmail/gmailtest"
	"most/core/store"
)

const exampleLogin = "reader@example.com"
const examplePassword = "fixture password"

func testMailTLS(t *testing.T) (server, client *tls.Config) {
	t.Helper()
	http := httptest.NewTLSServer(nil)
	defer http.Close()
	roots := x509.NewCertPool()
	roots.AddCert(http.Certificate())
	return &tls.Config{Certificates: http.TLS.Certificates, MinVersion: tls.VersionTLS12},
		&tls.Config{RootCAs: roots, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}
}

// popFixture is one message; the server refuses to hand over one without raw.
type popFixture struct {
	uidl string
	raw  []byte
}

func newPOP3Fixture(t *testing.T, config *tls.Config, input func() []popFixture) (string, func() []string) {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", config)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var commands []string
	var sessions sync.WaitGroup
	listening := make(chan struct{})
	go func() {
		defer close(listening)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			msgs := input()
			sessions.Add(1)
			go func() {
				defer sessions.Done()
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
				c := textproto.NewConn(conn)
				if c.PrintfLine("+OK ready") != nil {
					return
				}
				authenticated := false
				for {
					line, err := c.ReadLine()
					if err != nil {
						return
					}
					command, arg, _ := strings.Cut(line, " ")
					mu.Lock()
					commands = append(commands, command)
					mu.Unlock()
					switch command {
					case "USER":
						if arg != exampleLogin {
							_ = c.PrintfLine("-ERR invalid user")
						} else {
							_ = c.PrintfLine("+OK")
						}
					case "PASS":
						authenticated = arg == examplePassword
						if authenticated {
							_ = c.PrintfLine("+OK")
						} else {
							_ = c.PrintfLine("-ERR rejected")
						}
					case "UIDL":
						if !authenticated || c.PrintfLine("+OK") != nil {
							return
						}
						w := c.DotWriter()
						for i, m := range msgs {
							_, _ = fmt.Fprintf(w, "%d %s\n", i+1, m.uidl)
						}
						_ = w.Close()
					case "RETR":
						n, _ := strconv.Atoi(arg)
						if !authenticated || n <= 0 || n > len(msgs) {
							return
						}
						if msgs[n-1].raw == nil {
							_ = c.PrintfLine("-ERR message unavailable")
							continue
						}
						if c.PrintfLine("+OK") != nil {
							return
						}
						w := c.DotWriter()
						_, _ = w.Write(msgs[n-1].raw)
						_ = w.Close()
					case "QUIT":
						_ = c.PrintfLine("+OK")
						return
					default:
						_ = c.PrintfLine("-ERR invalid command")
						return
					}
				}
			}()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		<-listening
		sessions.Wait()
	})
	return ln.Addr().String(), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(commands)
	}
}

func TestPOP3UIDLSurvivesRenumberAndKeepsLocalState(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tlsServer, tlsClient := testMailTLS(t)
	first := popFixture{"fixture-a", mkMail("alice@example.com", exampleLogin, "", "Plans", "fixture-1@example.com", "", "First message\n.leading dot")}
	second := popFixture{"fixture-b", mkMail("alice@example.com", exampleLogin, "", "Re: Plans", "fixture-2@example.com", "fixture-1@example.com", "Second message")}
	var mu sync.Mutex
	messages := []popFixture{first}
	addr, log := newPOP3Fixture(t, tlsServer, func() []popFixture {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(messages)
	})
	st := openStore(t)
	sink := &testSink{}
	opts := Options{AccountID: "pop3:fixture", Address: exampleLogin, Provider: POP3Provider, POP3Addr: addr,
		Auth: AppPassword{Username: exampleLogin, Password: examplePassword}, Store: st,
		Blobs: &memBlobs{}, Sink: sink, Log: zerolog.Nop()}
	if err := st.UpsertAccount(ctx, &store.Account{ID: opts.AccountID, Kind: "email", Network: POP3Network}); err != nil {
		t.Fatal(err)
	}
	if err := VerifyContext(ctx, opts); err == nil || len(log()) != 0 {
		t.Fatal("untrusted TLS accepted or sent a credential")
	}
	opts.TLSConfig = tlsClient
	if err := VerifyContext(ctx, opts); err != nil {
		t.Fatal(err)
	}
	a := New(opts)
	if more, err := a.pollPOP3(ctx); more || err != nil || len(sink.added) != 1 {
		t.Fatalf("bootstrap: more=%v err=%v added=%d", more, err, len(sink.added))
	}
	it := sink.added[0]
	if sink.notified[it.NativeID] || !strings.Contains(it.Summary, ".leading dot") {
		t.Fatal("initial history was not silent or the dot-stuffed body changed")
	}
	if err := a.MarkThreadSeen(ctx, it.ConversationID); err != nil {
		t.Fatal(err)
	}
	if err := a.Action(ctx, it.ConversationID, it.ID, ActionDelete, ""); err == nil {
		t.Fatal("POP3 accepted a destructive action")
	}
	mu.Lock()
	messages = []popFixture{second, first}
	mu.Unlock()
	a = New(opts) // another process/session reads the same durable store
	if more, err := a.pollPOP3(ctx); more || err != nil || len(sink.added) != 2 {
		t.Fatalf("renumbered poll: more=%v err=%v added=%d", more, err, len(sink.added))
	}
	if got := sink.added[1]; got.ConversationID != it.ConversationID || !sink.notified[got.NativeID] {
		t.Fatal("live incoming message did not join its referenced thread")
	}
	retained, err := st.GetItem(ctx, it.ID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := DecodePayload(retained.Payload)
	if err != nil || !p.Seen {
		t.Fatal("POP3 read state did not survive polling")
	}
	retrieved := false
	for _, command := range log() {
		switch command {
		case "USER":
			retrieved = false
		case "RETR":
			retrieved = true
		case "DELE":
			t.Fatal("POP3 wrote a server deletion")
		case "QUIT":
			if retrieved {
				t.Fatal("POP3 allowed download-and-delete mode after RETR")
			}
		}
	}
}

// TestPOP3UnreadableMessageDoesNotBlockLaterMail: a message whose MIME does not parse becomes a
// placeholder, is not retrieved again, and the messages after it still arrive.
func TestPOP3UnreadableMessageDoesNotBlockLaterMail(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tlsServer, tlsClient := testMailTLS(t)
	bad := []byte("This line is not a header\r\nFrom: bob@example.com\r\nSubject: Broken\r\n\r\nBody\r\n")
	var mu sync.Mutex
	messages := []popFixture{
		{"fixture-before", mkMail("alice@example.com", exampleLogin, "", "Before", "pop-before@example.com", "", "First")},
		{"fixture-bad", bad},
		{"fixture-after", mkMail("alice@example.com", exampleLogin, "", "After", "pop-after@example.com", "", "Third")},
	}
	addr, log := newPOP3Fixture(t, tlsServer, func() []popFixture {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(messages)
	})
	st := openStore(t)
	sink := &testSink{}
	opts := Options{AccountID: "pop3:fixture", Address: exampleLogin, Provider: POP3Provider, POP3Addr: addr,
		Auth: AppPassword{Username: exampleLogin, Password: examplePassword}, Store: st,
		Blobs: &memBlobs{}, Sink: sink, Log: zerolog.Nop(), TLSConfig: tlsClient}
	if err := st.UpsertAccount(ctx, &store.Account{ID: opts.AccountID, Kind: "email", Network: POP3Network}); err != nil {
		t.Fatal(err)
	}
	a := New(opts)
	if more, err := a.pollPOP3(ctx); more || err != nil {
		t.Fatalf("an unparseable message failed the poll: more=%v err=%v", more, err)
	}
	subjects := func() []string {
		var out []string
		for _, it := range sink.added {
			p, err := DecodePayload(it.Payload)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, p.Subject)
		}
		return out
	}
	if got := subjects(); !slices.Equal(got, []string{"Before", unreadableTitle, "After"}) {
		t.Fatalf("stored %v around the unreadable message", got)
	}
	placeholder := sink.added[1]
	p, err := DecodePayload(placeholder.Payload)
	if err != nil || !p.Unreadable || p.RawSize == 0 || strings.Contains(p.Text, "Broken") || sink.notified[placeholder.NativeID] {
		t.Fatalf("wrong placeholder: %+v, %v", p, err)
	}
	convID, _, err := st.ConversationIDByNativeID(ctx, "pop3:fixture/thread/unreadable/INBOX")
	if err != nil || convID != placeholder.ConversationID {
		t.Fatalf("the placeholder is not in the unreadable conversation: %v", err)
	}
	mu.Lock()
	messages = append(messages, popFixture{"fixture-later", mkMail("alice@example.com", exampleLogin, "", "Later", "pop-later@example.com", "", "Fourth")})
	mu.Unlock()
	if more, err := a.pollPOP3(ctx); more || err != nil {
		t.Fatalf("the unreadable message blocked a later poll: more=%v err=%v", more, err)
	}
	if got := subjects(); len(got) != 4 || got[3] != "Later" || !sink.notified[sink.added[3].NativeID] {
		t.Fatalf("a later message did not arrive past the unreadable one: %v", got)
	}
	retrieved := 0
	for _, command := range log() {
		if command == "RETR" {
			retrieved++
		}
	}
	if retrieved != 4 {
		t.Fatalf("POP3 retrieved %d messages, want each of the 4 once", retrieved)
	}
}

// pop3Reader is a POP3 account over a fixture whose messages the test changes with set.
func pop3Reader(t *testing.T, messages ...popFixture) (a *Account, sink *testSink, set func(...popFixture), log func() []string) {
	t.Helper()
	tlsServer, tlsClient := testMailTLS(t)
	var mu sync.Mutex
	set = func(next ...popFixture) {
		mu.Lock()
		defer mu.Unlock()
		messages = next
	}
	addr, log := newPOP3Fixture(t, tlsServer, func() []popFixture {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(messages)
	})
	st := openStore(t)
	sink = &testSink{}
	opts := Options{AccountID: "pop3:fixture", Address: exampleLogin, Provider: POP3Provider, POP3Addr: addr,
		Auth: AppPassword{Username: exampleLogin, Password: examplePassword}, Store: st,
		Blobs: &memBlobs{}, Sink: sink, Log: zerolog.Nop(), TLSConfig: tlsClient}
	if err := st.UpsertAccount(context.Background(), &store.Account{ID: opts.AccountID, Kind: "email", Network: POP3Network}); err != nil {
		t.Fatal(err)
	}
	return New(opts), sink, set, log
}

func pop3Pass(t *testing.T, a *Account) {
	t.Helper()
	if more, err := a.pollPOP3(t.Context()); more || err != nil {
		t.Fatalf("poll: more=%v err=%v", more, err)
	}
}

func sinkSubjects(t *testing.T, sink *testSink) []string {
	t.Helper()
	var out []string
	for _, it := range sink.added {
		p, err := DecodePayload(it.Payload)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, p.Subject)
	}
	return out
}

func pop3Mail(subject string) []byte {
	return mkMail("alice@example.com", exampleLogin, "", subject, strings.ToLower(subject)+"@example.com", "", "Hello")
}

func pop3RetryList(t *testing.T, a *Account) map[string]*pop3Retry {
	t.Helper()
	retry := map[string]*pop3Retry{}
	if _, err := a.opts.Store.SourceStateJSON(t.Context(), a.ID(), "pop3_retry", &retry); err != nil {
		t.Fatal(err)
	}
	return retry
}

// TestPOP3RefusedMessageDoesNotBlockLaterMail: a message the server refuses waits on the retry
// list while the mail after it arrives, stays silent when the initial sync is late with it, and is
// quarantined on its fifth attempt (email.md, Messages that fail to store).
func TestPOP3RefusedMessageDoesNotBlockLaterMail(t *testing.T) {
	setRetryBackoff(t, 0)
	a, sink, set, _ := pop3Reader(t, popFixture{"late", nil}, popFixture{"gone", nil}, popFixture{"after", pop3Mail("After")})
	pop3Pass(t, a)
	if got := sinkSubjects(t, sink); !slices.Equal(got, []string{"After"}) {
		t.Fatalf("stored %v past the refused messages", got)
	}
	set(popFixture{"late", pop3Mail("Late")}, popFixture{"gone", nil}, popFixture{"after", pop3Mail("After")})
	pop3Pass(t, a)
	if got := sinkSubjects(t, sink); !slices.Equal(got, []string{"After", "Late"}) || sink.notified[sink.added[1].NativeID] {
		t.Fatalf("the late message of the initial sync: %v, notified %v", got, sink.notified)
	}
	for attempt := 3; attempt < maxStoreAttempts; attempt++ {
		pop3Pass(t, a)
	}
	if n := len(sink.added); n != 2 {
		t.Fatalf("quarantined before the last attempt: %d items", n)
	}
	pop3Pass(t, a)
	if got := sinkSubjects(t, sink); !slices.Equal(got, []string{"After", "Late", unreadableTitle}) {
		t.Fatalf("after the last attempt: %v", got)
	}
	if retry := pop3RetryList(t, a); len(retry) != 0 {
		t.Fatalf("a quarantined message stayed on the retry list: %+v", retry)
	}
}

// TestPOP3ServerRefusingEverythingLosesNoMail: while the server hands over nothing, nothing is
// quarantined, and the mail arrives once the server recovers.
func TestPOP3ServerRefusingEverythingLosesNoMail(t *testing.T) {
	setRetryBackoff(t, 0)
	a, sink, set, _ := pop3Reader(t, popFixture{"one", nil}, popFixture{"two", nil})
	for range maxStoreAttempts + 2 {
		pop3Pass(t, a)
	}
	if len(sink.added) != 0 {
		t.Fatalf("stored %v while the server refused everything", sinkSubjects(t, sink))
	}
	set(popFixture{"one", pop3Mail("One")}, popFixture{"two", pop3Mail("Two")})
	pop3Pass(t, a)
	if got := sinkSubjects(t, sink); !slices.Equal(got, []string{"One", "Two"}) {
		t.Fatalf("after the server recovered: %v", got)
	}
}

// TestPOP3StoreFailureWaitsForItsBackoff: a message that fails to store does not end the poll and is
// not retrieved again before its backoff has passed.
func TestPOP3StoreFailureWaitsForItsBackoff(t *testing.T) {
	setRetryBackoff(t, time.Hour)
	a, sink, _, log := pop3Reader(t, popFixture{"one", pop3Mail("One")})
	restore := failInserts(t, a.opts.Store, "pop-", true)
	pop3Pass(t, a)
	pop3Pass(t, a)
	retrieved := 0
	for _, command := range log() {
		if command == "RETR" {
			retrieved++
		}
	}
	if retrieved != 1 || len(sink.added) != 0 {
		t.Fatalf("retrieved %d times, stored %d", retrieved, len(sink.added))
	}
	restore()
	retry := pop3RetryList(t, a)
	if len(retry) != 1 {
		t.Fatalf("retry list: %+v", retry)
	}
	for _, e := range retry {
		if e.Class != failStore || e.Attempts != 1 {
			t.Fatalf("retry entry: %+v", e)
		}
		e.Next = 0
	}
	if err := a.opts.Store.SetSourceStateJSON(t.Context(), a.ID(), "pop3_retry", retry); err != nil {
		t.Fatal(err)
	}
	pop3Pass(t, a)
	if got := sinkSubjects(t, sink); !slices.Equal(got, []string{"One"}) || len(pop3RetryList(t, a)) != 0 {
		t.Fatalf("after the backoff: %v", got)
	}
}

// TestPOP3ReplyJoinsTheLatestMessageItNames: a reply that names several stored messages joins the
// conversation of the last one in its References.
func TestPOP3ReplyJoinsTheLatestMessageItNames(t *testing.T) {
	a, sink, _, _ := pop3Reader(t, popFixture{"one", pop3Mail("One")}, popFixture{"two", pop3Mail("Two")},
		popFixture{"reply", mkReply("alice@example.com", exampleLogin, "Re: Both", "reply@example.com",
			[]string{"one@example.com", "two@example.com", "missing@example.com"}, "Yes")})
	pop3Pass(t, a)
	if len(sink.added) != 3 || sink.added[0].ConversationID == sink.added[1].ConversationID ||
		sink.added[2].ConversationID != sink.added[1].ConversationID {
		t.Fatalf("stored %v in the wrong conversations", sinkSubjects(t, sink))
	}
}

// TestStoppedPOP3PollFinishesTheThreadsItStored: an account stopped in the middle of a poll still
// counts the message it stored as unread, because the next poll skips it as known.
func TestStoppedPOP3PollFinishesTheThreadsItStored(t *testing.T) {
	a, sink, set, _ := pop3Reader(t, popFixture{"old", pop3Mail("Old")})
	pop3Pass(t, a)
	set(popFixture{"old", pop3Mail("Old")}, popFixture{"one", pop3Mail("One")}, popFixture{"two", pop3Mail("Two")})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a.opts.Sink = cancelOnAdd{sink, cancel}
	if _, err := a.pollPOP3(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("the stopped poll returned %v", err)
	}
	if got := sinkSubjects(t, sink); !slices.Equal(got, []string{"Old", "One"}) {
		t.Fatalf("stored %v before the stop", got)
	}
	conv, err := a.opts.Store.GetConversation(t.Context(), sink.added[1].ConversationID)
	if err != nil || conv.UnreadCount != 1 {
		t.Fatalf("the stored message is not unread: %+v, %v", conv, err)
	}
}

func TestGenericIMAPTLSAndUIDValidity(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tlsServer, tlsClient := testMailTLS(t)
	fake := gmailtest.NewTLS(t, exampleLogin, examplePassword, tlsServer)
	st := openStore(t)
	sink := &testSink{}
	opts := Options{AccountID: "imap:fixture", Address: exampleLogin, Provider: IMAPProvider, IMAPAddr: fake.Addr(),
		Auth: AppPassword{Username: exampleLogin, Password: examplePassword}, Store: st, Blobs: &memBlobs{}, Sink: sink,
		Log: zerolog.Nop(), TLSConfig: tlsClient}
	if err := VerifyContext(ctx, opts); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertAccount(ctx, &store.Account{ID: opts.AccountID, Kind: "email", Network: IMAPNetwork}); err != nil {
		t.Fatal(err)
	}
	fake.Add(&gmailtest.Msg{Raw: mkMail("alice@example.com", exampleLogin, "", "Plans", "fixture-root@example.com", "", "First")})
	a := New(opts)
	sync := func() {
		t.Helper()
		c, err := dialAccountIMAP(ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Logout()
		if err = opts.Auth.LoginIMAP(c); err != nil {
			t.Fatal(err)
		}
		mb, err := c.Select("INBOX", false)
		if err != nil || mb.UidValidity == 0 {
			t.Fatalf("select: %v", err)
		}
		if err = a.sync(ctx, c, true); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	if len(sink.added) != 1 || a.CanSend() {
		t.Fatal("IMAP did not receive one message or offers sends")
	}
	fake.RenumberInbox(8, 1)
	fake.Add(&gmailtest.Msg{Flags: []string{imap.SeenFlag}, Raw: mkMail("alice@example.com", exampleLogin, "", "Re: Plans", "fixture-next@example.com", "fixture-root@example.com", "Second")})
	sync()
	if len(sink.added) != 2 || sink.added[0].ConversationID != sink.added[1].ConversationID {
		t.Fatal("IMAP UID reset duplicated or disconnected the thread")
	}
	item, err := st.GetItem(ctx, sink.added[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := DecodePayload(item.Payload)
	if err != nil || p.UIDValidity != 8 || p.UID != 1 {
		t.Fatalf("local message kept obsolete UID: %v", err)
	}
}
