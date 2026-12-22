package devicesync

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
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
)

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
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	stop := context.AfterFunc(active.ctx, cancel)
	defer stop()
	var message ChatMessage
	if err := decodeJSON(http.MaxBytesReader(w, r.Body, maxChatRequest), &message); err != nil {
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

func (n *Node[T]) sendChat(ctx context.Context, identity tls.Certificate, active *peerState, peer peerRecord) error {
	for i := range maxChatMessagesPerRun {
		if !n.allowed() || ctx.Err() != nil {
			return ErrPaused
		}
		message, err := n.opts.Chat.Next(ctx, peer.ID)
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
		if err := n.sendChatMessage(ctx, identity, active, peer, message); err != nil {
			return err
		}
		if message.ID == "" {
			return nil
		}
	}
	return nil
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
	return n.opts.Chat.Acknowledge(ctx, peer.ID, message.ID)
}

func (n *Node[T]) setChatSending(peer *peerState, sending bool) {
	n.mu.Lock()
	peer.chatSending = sending
	n.mu.Unlock()
}
