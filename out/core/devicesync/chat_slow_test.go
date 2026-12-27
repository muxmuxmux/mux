package devicesync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func attachmentMessage(data []byte) ChatMessage {
	sum := sha256.Sum256(data)
	return ChatMessage{ID: strings.Repeat("c", 32), Body: "Fixture caption", Time: time.Now().UnixMilli(),
		Attachment: &ChatAttachment{Name: "test.png", Hash: hex.EncodeToString(sum[:]), Data: data}}
}

// quietSender reopens a's link to its only peer without the poll goroutine, so every check is explicit.
func quietSender(t *testing.T, a *Node[string], chat *ChatOptions) (*Node[string], *peerState) {
	t.Helper()
	target := a.Status().Peers[0].ID
	a.mu.Lock()
	record, identity := a.peers[target].peerRecord, a.identity
	a.mu.Unlock()
	a.Close()
	sender := &Node[string]{
		ctx: t.Context(), identity: identity, allowLoopback: true, server: &http.Server{},
		peers: make(map[string]*peerState), queued: make(map[string]bool), wake: make(chan struct{}, 1),
		opts: Options[string]{LANRendezvous: true, Chat: chat},
	}
	peer := sender.newPeer(record)
	t.Cleanup(peer.cancel)
	sender.peers[target] = peer
	sender.rendezvous.cancel = func() {}
	return sender, peer
}

// TestRefusedAttachmentUploadsLessOften: an attachment a reachable peer does not accept is not
// uploaded again at every check, the link is still checked meanwhile, and a manual sync tries it.
func TestRefusedAttachmentUploadsLessOften(t *testing.T) {
	aChat, bChat := &chatFixture{}, &chatFixture{}
	a := testHistory("desktop").openWithChat(t, aChat.options())
	uploads := 0
	refuse := bChat.options()
	refuse.Receive = func(context.Context, Peer, ChatMessage) error {
		uploads++
		return errors.New("fixture storage is full")
	}
	b := testHistory("phone").openWithChat(t, refuse)
	invite, err := a.InviteFor("Fixture desktop", testAddress, PurposeMessages)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.Pair(t.Context(), "Fixture phone", invite.Invite, testAddress); err != nil {
		t.Fatal(err)
	}
	sender, peer := quietSender(t, a, aChat.options())
	target := peer.ID

	message := attachmentMessage([]byte{1, 4, 2})
	aChat.pending = &message
	check := func(when string, want int, status string) {
		t.Helper()
		sender.pull(target, false)
		if uploads != want || peer.status.ChatError != status {
			t.Fatalf("%s: %d uploads, status %q; want %d, %q", when, uploads, peer.status.ChatError, want, status)
		}
	}
	check("the first check", 1, "chat_unavailable")
	check("a check during the wait", 1, "")
	if !peer.status.Connected {
		t.Fatal("the link was not checked during the wait")
	}
	if err = sender.Sync(target); err != nil {
		t.Fatal(err)
	}
	check("a manual sync", 2, "chat_unavailable")
	sender.RetryUnreachable()
	check("a host signal", 3, "chat_unavailable")
	check("a check during the wait", 3, "")
	peer.attachmentRetry.at = time.Now()
	check("a check after the wait", 4, "chat_unavailable")
	if peer.attachmentRetry.delay != 2*pollInterval {
		t.Fatalf("the wait did not grow: %v", peer.attachmentRetry.delay)
	}
	// Another message is not held back by the earlier one's wait.
	text := ChatMessage{ID: strings.Repeat("d", 32), Body: "Hello", Time: 1}
	aChat.pending = &text
	check("a text message", 5, "chat_unavailable")
}

// TestIncognitoEndsAnUpload: Incognito turned on during an upload ends it, and the attachment is due
// again as soon as Incognito is off.
func TestIncognitoEndsAnUpload(t *testing.T) {
	aChat, bChat := &chatFixture{}, &chatFixture{}
	a := testHistory("desktop").openWithChat(t, aChat.options())
	b := testHistory("phone").openWithChat(t, bChat.options())
	invite, err := a.InviteFor("Fixture desktop", testAddress, PurposeMessages)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.Pair(t.Context(), "Fixture phone", invite.Invite, testAddress); err != nil {
		t.Fatal(err)
	}
	// Incognito turns on a few reads into the upload.
	var uploading, incognito atomic.Bool
	var reads atomic.Int32
	options := aChat.options()
	next := options.Next
	options.Next = func(ctx context.Context, peer string) (*ChatMessage, error) {
		uploading.Store(true)
		return next(ctx, peer)
	}
	sender, peer := quietSender(t, a, options)
	sender.opts.Allow = func() bool {
		if uploading.Load() && reads.Add(1) > 3 {
			incognito.Store(true)
		}
		return !incognito.Load()
	}
	message := attachmentMessage(bytes.Repeat([]byte{7}, 3<<20))
	aChat.pending = &message
	received := func() int {
		bChat.mu.Lock()
		defer bChat.mu.Unlock()
		return bChat.attempts
	}
	sender.pull(peer.ID, false)
	if !incognito.Load() || received() != 0 || peer.status.ChatError != "paused" {
		t.Fatalf("after Incognito: %d attachments arrived, status %q", received(), peer.status.ChatError)
	}
	if peer.attachmentRetry != (peerRetry{}) {
		t.Fatal("Incognito counted as the peer's refusal")
	}
	reads.Store(-1 << 30)
	incognito.Store(false)
	// The peer's one slot for direct messages can still be ending the first upload.
	await(t, func() bool {
		peer.attachmentRetry = peerRetry{}
		sender.pull(peer.ID, false)
		return received() == 1
	})
}

// TestUnpairEndsAnUpload: removing a link does not wait for an attachment that is still arriving.
func TestUnpairEndsAnUpload(t *testing.T) {
	a := testHistory("desktop").openWithChat(t, (&chatFixture{}).options())
	b := testHistory("phone").openWithChat(t, (&chatFixture{}).options())
	invite, err := a.InviteFor("Fixture desktop", testAddress, PurposeMessages)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.Pair(t.Context(), "Fixture phone", invite.Invite, testAddress); err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	sender := b.identity.Leaf
	b.mu.Unlock()
	b.Close()
	id := a.Status().Peers[0].ID
	body, stalled := io.Pipe()
	t.Cleanup(func() { _ = stalled.Close() })
	reading := make(chan struct{})
	var once sync.Once
	go func() {
		for {
			r := httptest.NewRequest(http.MethodPost, messagePath, readerFunc(func(p []byte) (int, error) {
				once.Do(func() { close(reading) })
				return body.Read(p)
			}))
			r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{sender}}
			w := &stalledResponse{httptest.NewRecorder(), stalled}
			a.serveChat(w, r)
			if w.Code != http.StatusServiceUnavailable {
				return
			}
			time.Sleep(10 * time.Millisecond) // the pairing's own checks can still use the one slot
		}
	}()
	select {
	case <-reading:
	case <-time.After(10 * time.Second):
		t.Fatal("the upload did not start")
	}
	removed := make(chan error, 1)
	go func() { removed <- a.Unpair(id) }()
	select {
	case err = <-removed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("removing the link waited for the upload")
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// stalledResponse belongs to a request whose body stops arriving: only a read deadline ends it.
type stalledResponse struct {
	*httptest.ResponseRecorder
	body *io.PipeWriter
}

func (r *stalledResponse) SetReadDeadline(at time.Time) error {
	if !at.After(time.Now()) {
		return r.body.CloseWithError(os.ErrDeadlineExceeded)
	}
	return nil
}

// deadlineRecorder is a response whose connection notes the deadlines a handler sets.
type deadlineRecorder struct {
	*httptest.ResponseRecorder
	read, write time.Time
}

func (r *deadlineRecorder) SetReadDeadline(at time.Time) error  { r.read = at; return nil }
func (r *deadlineRecorder) SetWriteDeadline(at time.Time) error { r.write = at; return nil }

// TestLargeAttachmentHasTimeToArrive: both devices give a request time in proportion to its size, so
// an attachment of the largest size arrives over a link of about 1 Mbit/s, and a probe gets no more
// than before.
func TestLargeAttachmentHasTimeToArrive(t *testing.T) {
	if got := chatTimeout(0); got != requestTimeout {
		t.Errorf("an empty request may take %v", got)
	}
	if got := chatTimeout(-1); got != requestTimeout {
		t.Errorf("a request of unknown size may take %v", got)
	}
	largest := chatTimeout(maxChatRequest)
	if largest < maxChatRequest/minChatRate*time.Second || largest > 100*time.Second || chatTimeout(maxChatRequest*4) != largest {
		t.Errorf("the largest request may take %v", largest)
	}

	chat := &chatFixture{}
	cert, seed, err := newIdentity()
	if err != nil {
		t.Fatal(err)
	}
	senderDER, _, err := newIdentity()
	if err != nil {
		t.Fatal(err)
	}
	sender, err := parsePeerCertificate(senderDER)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := json.Marshal(savedState{
		Version: scopedStateVersion, Cert: cert, Seed: seed, Port: 7779,
		Peers: []peerRecord{{ID: fingerprint(sender), Name: "Fixture phone", Address: "192.168.1.40:7780", Purpose: PurposeMessages}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Restore the paired receiver without starting its listener or background checks.
	receiver := &Node[string]{
		ctx: t.Context(), opts: Options[string]{Chat: chat.options()},
		peers: make(map[string]*peerState), queued: make(map[string]bool),
		wake: make(chan struct{}, 1), chatSlots: make(chan struct{}, 1),
	}
	if err = receiver.load(saved); err != nil {
		t.Fatal(err)
	}
	message := attachmentMessage(bytes.Repeat([]byte{7}, 3<<20))
	body, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, messagePath, bytes.NewReader(body))
	r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{sender}}
	w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	receiver.serveChat(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("attachment response: %d, %s", w.Code, w.Body.String())
	}
	if least := 25 * time.Second; time.Until(w.read) < least || !w.write.After(w.read) {
		t.Fatalf("a request of %d bytes may arrive for %v and be answered for %v", len(body), time.Until(w.read), time.Until(w.write))
	}
	stored := chat.received[message.ID].Attachment
	if chat.attempts != 1 || len(chat.received) != 1 || stored == nil || !bytes.Equal(stored.Data, message.Attachment.Data) {
		t.Fatalf("attachment was not stored exactly once: %d receive calls, %d stored messages", chat.attempts, len(chat.received))
	}
}
