package devicesync

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	PurposeMessages = "messages"
	MaxChatMedia    = 8 << 20
	MaxChatBody     = 32 << 10
	// Allow base64 and worst-case JSON escaping of the caption and filename.
	maxChatRequest        = ((MaxChatMedia + 2) / 3 * 4) + (6 * MaxChatBody) + 4096
	maxChatMessagesPerRun = 4
	// The slowest link, in bytes per second, on which an attachment is still expected to arrive.
	minChatRate = 128 << 10
)

// chatTimeout is how long a direct message request of size bytes may take on either device.
func chatTimeout(size int64) time.Duration {
	size = min(max(size, 0), maxChatRequest)
	return requestTimeout + time.Duration(size)*time.Second/minChatRate
}

// allowedReader ends a direct message transfer when Incognito turns on during it, because an
// attachment can take more than a minute.
type allowedReader struct {
	io.Reader
	allowed func() bool
}

func (r allowedReader) Read(p []byte) (int, error) {
	if !r.allowed() {
		return 0, ErrPaused
	}
	return r.Reader.Read(p)
}

// ChatMessage is addressed to the authenticated peer on the connection. It carries no
// filesystem path, remote URL, provider identity, or caller-supplied recipient.
type ChatMessage struct {
	ID         string          `json:"id,omitempty"`
	Body       string          `json:"body,omitempty"`
	Time       int64           `json:"time,omitempty"`
	Attachment *ChatAttachment `json:"attachment,omitempty"`
}

type ChatAttachment struct {
	Name string `json:"name"`
	Hash string `json:"sha256"`
	Data []byte `json:"data"`
}

type ChatOptions struct {
	Next        func(context.Context, string) (*ChatMessage, error)
	Receive     func(context.Context, Peer, ChatMessage) error
	Acknowledge func(context.Context, string, string) error
}

type chatResponse struct {
	ID string `json:"id,omitempty"`
}

const (
	purposeBoth        = "history_and_messages"
	scopedStateVersion = 2
)

func permits(grant, purpose string) bool {
	return grant == purpose || grant == purposeBoth && (purpose == "" || purpose == PurposeMessages)
}

func validPurpose(purpose string) bool {
	return purpose == "" || purpose == PurposeMessages || purpose == purposeBoth
}

func (n *Node[T]) supportsPurpose(purpose string) bool {
	return purpose == "" || n.opts.Chat != nil && validPurpose(purpose)
}

// MessagingPeer returns a peer explicitly paired for direct chats.
func (n *Node[T]) MessagingPeer(id string) (Peer, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	peer := n.peers[id]
	if n.closed || peer == nil || !permits(peer.Purpose, PurposeMessages) {
		return Peer{}, false
	}
	return peer.status, true
}

// Valid checks the full envelope before bytes are accepted into the recipient's Store.
func (m ChatMessage) Valid() bool {
	digest, err := hex.DecodeString(m.ID)
	if err != nil || len(digest) != 16 || m.ID != strings.ToLower(m.ID) || m.Time <= 0 ||
		len(m.Body) > MaxChatBody || !utf8.ValidString(m.Body) {
		return false
	}
	if m.Attachment == nil {
		return strings.TrimSpace(m.Body) != ""
	}
	a := m.Attachment
	if !ValidChatFilename(a.Name) || len(a.Data) == 0 || len(a.Data) > MaxChatMedia {
		return false
	}
	hash := sha256.Sum256(a.Data)
	return a.Hash == hex.EncodeToString(hash[:])
}

func ValidChatFilename(name string) bool {
	return strings.TrimSpace(name) == name && name != "" && name != "." && name != ".." &&
		len(name) <= 240 && utf8.ValidString(name) && !strings.ContainsAny(name, "/\\") &&
		strings.IndexFunc(name, unicode.IsControl) < 0
}

func (n *Node[T]) serveChat(w http.ResponseWriter, r *http.Request) {
	cert := r.TLS.PeerCertificates[0]
	peerID := fingerprint(cert)
	active := n.admit(peerID, PurposeMessages)
	if active == nil || !currentCertificate(cert) {
		if active != nil {
			active.active.Done()
		}
		http.Error(w, "a direct-message link is required", http.StatusForbidden)
		return
	}
	defer active.active.Done()
	select {
	case n.chatSlots <- struct{}{}:
		defer func() { <-n.chatSlots }()
	default:
		http.Error(w, "device messaging is busy", http.StatusServiceUnavailable)
		return
	}
	limit := chatTimeout(r.ContentLength)
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	// The server's own limits fit a request without an attachment.
	control, now := http.NewResponseController(w), time.Now()
	_ = control.SetReadDeadline(now.Add(limit))
	_ = control.SetWriteDeadline(now.Add(limit + requestTimeout))
	// Unpair waits for this request, and a cancelled context does not stop a body that is arriving.
	stop := context.AfterFunc(active.ctx, func() {
		cancel()
		_ = control.SetReadDeadline(time.Now())
	})
	defer stop()
	var message ChatMessage
	body := allowedReader{http.MaxBytesReader(w, r.Body, maxChatRequest), n.allowed}
	if err := decodeJSON(body, &message); err != nil {
		http.Error(w, "invalid message", http.StatusBadRequest)
		return
	}
	probe := message == (ChatMessage{})
	peer, ok := n.MessagingPeer(peerID)
	if !ok || !n.allowed() || ctx.Err() != nil {
		http.Error(w, "device messaging is unavailable", http.StatusServiceUnavailable)
		return
	}
	if !probe {
		if !message.Valid() {
			http.Error(w, "invalid message", http.StatusBadRequest)
			return
		}
		if err := n.opts.Chat.Receive(ctx, peer, message); err != nil {
			http.Error(w, "message could not be saved", http.StatusServiceUnavailable)
			return
		}
	}
	n.observePeerAddress(active, r.RemoteAddr)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(chatResponse{ID: message.ID})
}

// sendChat delivers the peer's queued messages in order. An attachment has its own time limit, so
// what is still queued after a long upload waits for the next check.
func (n *Node[T]) sendChat(identity tls.Certificate, active *peerState, peer peerRecord) error {
	started := time.Now()
	for i := range maxChatMessagesPerRun {
		if !n.allowed() || active.ctx.Err() != nil {
			return ErrPaused
		}
		if i != 0 && time.Since(started) > syncTimeout {
			return nil
		}
		message, err := n.nextChat(active, peer)
		if err != nil {
			return err
		}
		if message == nil {
			if i != 0 {
				return nil
			}
			// A probe has no content and does not reach the Store on the receiving device.
			message = &ChatMessage{}
		}
		err = n.sendChatMessage(active.ctx, identity, active, peer, message)
		if message.Attachment != nil {
			n.recordAttachmentSend(active, message.ID, err)
		}
		if err != nil {
			return err
		}
		if message.ID == "" {
			return nil
		}
	}
	return nil
}

// nextChat returns the peer's first queued message, or nil when there is none or its attachment
// waits after failed uploads.
func (n *Node[T]) nextChat(active *peerState, peer peerRecord) (*ChatMessage, error) {
	ctx, cancel := context.WithTimeout(active.ctx, syncTimeout)
	defer cancel()
	message, err := n.opts.Chat.Next(ctx, peer.ID)
	if err != nil || message == nil || message.Attachment == nil {
		return message, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if active.attachmentID == message.ID && !active.attachmentRetry.due(time.Now()) {
		return nil, nil
	}
	return message, nil
}

// recordAttachmentSend spaces out the uploads of an attachment that a reachable peer does not accept,
// for example because the link is too slow. A failed dial sent nothing and has its own schedule, and
// Incognito is not the peer's refusal.
func (n *Node[T]) recordAttachmentSend(active *peerState, id string, err error) {
	if peerConnectionFailed(err) || errors.Is(err, ErrPaused) || active.ctx.Err() != nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if err == nil || active.attachmentID != id {
		active.attachmentID, active.attachmentRetry = id, peerRetry{}
	}
	if err != nil {
		active.attachmentRetry.failed(time.Now())
	}
}

func (n *Node[T]) sendChatMessage(ctx context.Context, identity tls.Certificate, active *peerState, peer peerRecord, message *ChatMessage) error {
	if message.ID != "" {
		n.setChatSending(active, true)
		defer n.setChatSending(active, false)
	}
	var response chatResponse
	if err := n.peerCall(ctx, identity, peer, messagePath, message, &response, 4096); err != nil {
		return err
	}
	if response.ID != message.ID {
		return ErrInvalidResponse
	}
	if message.ID == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	return n.opts.Chat.Acknowledge(ctx, peer.ID, message.ID)
}

func (n *Node[T]) setChatSending(peer *peerState, sending bool) {
	n.mu.Lock()
	peer.chatSending = sending
	n.mu.Unlock()
}
