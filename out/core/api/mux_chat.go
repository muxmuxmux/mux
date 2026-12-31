package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"maunium.net/go/mautrix/event"

	"most/core/devicesync"
	"most/core/people"
	"most/core/store"
)

const muxChatNetwork = "muxchat"

func muxChatAccount(peer string) string { return muxChatNetwork + ":" + peer }

func muxChatNative(peer string) string { return muxChatAccount(peer) + "/dm" }

func muxChatItem(peer, direction, message string) string {
	return muxChatAccount(peer) + "/" + direction + "/" + message
}

func muxChatConversation(conv *store.Conversation) bool {
	if conv == nil || conv.Network != muxChatNetwork || conv.ArchiveReadOnly || conv.Kind != "dm" || conv.Request {
		return false
	}
	peer, ok := strings.CutPrefix(conv.AccountID, muxChatNetwork+":")
	return ok && len(peer) == 64 && conv.NativeID == muxChatNative(peer)
}

func (c *Core) muxChatPeer(conv *store.Conversation) (devicesync.Peer, bool) {
	if !muxChatConversation(conv) || c.deviceSync == nil {
		return devicesync.Peer{}, false
	}
	return c.deviceSync.MessagingPeer(strings.TrimPrefix(conv.AccountID, muxChatNetwork+":"))
}

func (c *Core) openMuxChat(ctx context.Context, peer devicesync.Peer) (*store.Conversation, int64, error) {
	accountID := muxChatAccount(peer.ID)
	if err := c.Store.UpsertAccount(ctx, &store.Account{
		ID: accountID, Kind: "chat", Network: muxChatNetwork, RemoteName: peer.Name, State: "CONNECTED",
	}); err != nil {
		return nil, 0, err
	}
	identity, _, err := c.Store.EnsureIdentity(ctx, muxChatNetwork, peer.ID, "")
	if err != nil {
		return nil, 0, err
	}
	ident, err := c.Store.GetIdentity(ctx, identity)
	if err != nil {
		return nil, 0, err
	}
	if ident != nil && ident.DisplayName != peer.Name {
		if err = c.Store.SetIdentityName(ctx, identity, peer.Name); err != nil {
			return nil, 0, err
		}
	}
	person, err := people.Resolve(ctx, c.Store, identity)
	if err != nil {
		return nil, 0, err
	}
	id, created, err := c.Store.EnsureConversation(ctx, muxChatNative(peer.ID), accountID, "dm")
	if err != nil {
		return nil, 0, err
	}
	if err = c.Store.AddConversationIdentity(ctx, id, identity); err != nil {
		return nil, 0, err
	}
	if created {
		if err = c.Store.SetConversationThreadPerson(ctx, id, person); err != nil {
			return nil, 0, err
		}
	}
	conv, err := c.Store.GetConversation(ctx, id)
	if err != nil || conv == nil {
		return nil, 0, errors.New("the Mux chat is unavailable")
	}
	if conv.Title != peer.Name {
		if err = c.Store.SetConversationTitle(ctx, id, peer.Name); err != nil {
			return nil, 0, err
		}
		conv.Title = peer.Name
	}
	return conv, identity, nil
}

func (c *Core) handleMuxChatOpen(ctx context.Context, params json.RawMessage) (any, error) {
	p, err := parse[struct {
		PeerID    string `json:"peer_id"`
		ProfileID string `json:"profile_id"`
	}](params)
	if err != nil || c.deviceSync == nil {
		return nil, devicesync.ErrPeerNotFound
	}
	peer, ok := c.deviceSync.MessagingPeer(p.PeerID)
	if !ok {
		return nil, devicesync.ErrPeerNotFound
	}
	conv, err := c.openMuxChatInProfile(ctx, peer, p.ProfileID)
	if err != nil {
		return nil, err
	}
	return struct {
		ConversationID int64  `json:"conversation_id"`
		Title          string `json:"title"`
	}{conv.ID, conv.Title}, nil
}

func (c *Core) openMuxChatInProfile(ctx context.Context, peer devicesync.Peer, profileID string) (*store.Conversation, error) {
	conv, _, err := c.openMuxChat(ctx, peer)
	if err != nil {
		return nil, err
	}
	if err = c.chatSendAccess(conv, chatSendProfile(profileID)); err != nil {
		return nil, err
	}
	(*sink)(c).ConversationChanged(ctx, conv.ID)
	return conv, nil
}

func (c *Core) muxChatFeatures(conv *store.Conversation, f *Features) {
	f.NetworkName = "Mux messages"
	f.SendTyping, f.ReceiptBanner, f.FetchLinkPreviews = false, false, false
	if _, ok := c.muxChatPeer(conv); !ok {
		f.UnavailableReason = "Link this device for messages to send"
		return
	}
	if c.receiptPolicy().Incognito {
		f.UnavailableReason = "Mux messages are paused in Incognito"
		return
	}
	f.Chat = true
	kinds := make(map[string]*MediaKind)
	for _, kind := range []string{"image", "file"} {
		kinds[kind] = &MediaKind{MimeTypes: map[string]int{"*/*": 2}, Caption: true,
			MaxCaptionLength: devicesync.MaxChatBody, MaxSize: devicesync.MaxChatMedia}
	}
	f.Media = &MediaFeatures{Kinds: kinds}
}

func (c *Core) queueMuxChat(conv *store.Conversation, body string, attachment *devicesync.ChatAttachment) (*store.Item, error) {
	return c.queueMuxChatContext(c.ctx, conv, body, attachment)
}

func (c *Core) queueMuxChatContext(ctx context.Context, conv *store.Conversation, body string, attachment *devicesync.ChatAttachment) (*store.Item, error) {
	peer, ok := c.muxChatPeer(conv)
	if !ok {
		return nil, devicesync.ErrPeerNotFound
	}
	if c.receiptPolicy().Incognito {
		return nil, devicesync.ErrPaused
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, err
	}
	msg := devicesync.ChatMessage{ID: hex.EncodeToString(random[:]), Body: body,
		Time: time.Now().UnixMilli(), Attachment: attachment}
	if !msg.Valid() {
		return nil, errors.New("the Mux message is empty or exceeds its size limit")
	}
	item, err := c.muxChatItemFor(conv, peer.ID, msg, nil)
	if err != nil {
		return nil, err
	}
	added, err := c.Store.InsertItem(ctx, item, false)
	if err != nil {
		return nil, err
	}
	if !added {
		return nil, errors.New("this Mux message is already queued")
	}
	(*sink)(c).ItemAdded(c.ctx, item, false)
	_ = c.deviceSync.Sync(peer.ID)
	return c.Store.GetItem(c.ctx, item.ID)
}

func readMuxChatFile(path string) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > devicesync.MaxChatMedia || st.Size() < 1 {
		return nil, errors.New("choose a file no larger than 8 MiB")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("the attachment could not be opened")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, devicesync.MaxChatMedia+1))
	if err != nil || len(data) > devicesync.MaxChatMedia || len(data) == 0 {
		return nil, errors.New("the attachment is empty, unreadable or too large")
	}
	return data, nil
}

func (c *Core) sendMuxChatAttachment(conv *store.Conversation, p *mediaParams) (*store.Item, error) {
	if err := c.chatSendAccess(conv, chatSendProfile(p.ProfileID)); err != nil {
		return nil, err
	}
	if _, ok := c.muxChatPeer(conv); !ok {
		return nil, devicesync.ErrPeerNotFound
	}
	if c.receiptPolicy().Incognito {
		return nil, devicesync.ErrPaused
	}
	if (p.Kind != "image" && p.Kind != "file") || p.ReplyTo != "" {
		return nil, errors.New("choose a photo or file to send in this Mux chat")
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		name = "Attachment"
	}
	if !devicesync.ValidChatFilename(name) {
		return nil, errors.New("choose an attachment with a valid name")
	}
	data, err := readMuxChatFile(p.Path)
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(data)
	return c.queueMuxChat(conv, p.Caption, &devicesync.ChatAttachment{Name: name, Hash: hex.EncodeToString(hash[:]), Data: data})
}

func (c *Core) muxChatItemFor(conv *store.Conversation, peer string, msg devicesync.ChatMessage, sender *int64) (*store.Item, error) {
	content := event.MessageEventContent{MsgType: event.MsgText, Body: msg.Body}
	item := &store.Item{AccountID: conv.AccountID, ConversationID: conv.ID, Kind: "message",
		EventType: event.EventMessage.Type, TS: min(msg.Time, time.Now().UnixMilli()), SenderIdentityID: sender,
		FromMe: sender == nil, Summary: msg.Body, NativeID: muxChatItem(peer, "in", msg.ID)}
	if item.FromMe {
		item.NativeID = muxChatItem(peer, "out", msg.ID)
		item.SendStatus = "pending"
	}
	if a := msg.Attachment; a != nil {
		hash, err := c.blobs.Put(a.Data)
		if err != nil || hash != a.Hash {
			return nil, errors.New("the attachment could not be saved")
		}
		item.BlobRef = hash
		content.URL = c.blobs.URI(hash)
		mime := http.DetectContentType(a.Data)
		switch mime {
		case "image/jpeg", "image/png", "image/gif", "image/webp":
			content.MsgType = event.MsgImage
		default:
			mime = "application/octet-stream"
			content.MsgType = event.MsgFile
		}
		content.Info = &event.FileInfo{MimeType: mime, Size: len(a.Data)}
		if content.Body == "" {
			content.Body = a.Name
			item.Summary = a.Name
		} else {
			content.FileName = a.Name
		}
	}
	raw, err := json.Marshal(content)
	item.Payload = raw
	return item, err
}

func (c *Core) receiveMuxChat(ctx context.Context, peer devicesync.Peer, msg devicesync.ChatMessage) error {
	if !msg.Valid() {
		return errors.New("invalid Mux message")
	}
	if c.receiptPolicy().Incognito || ctx.Err() != nil {
		return devicesync.ErrPaused
	}
	// The hash binds the exact text, time and attachment identity without serializing
	// the attachment bytes again. Validate above before looking up a receipt.
	metadata := msg
	if a := msg.Attachment; a != nil {
		metadata.Attachment = &devicesync.ChatAttachment{Name: a.Name, Hash: a.Hash}
	}
	raw, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	received, err := c.Store.MuxChatReceived(ctx, muxChatAccount(peer.ID), msg.ID, digest)
	if err != nil || received {
		return err
	}
	conv, sender, err := c.openMuxChat(ctx, peer)
	if err != nil {
		return err
	}
	item, err := c.muxChatItemFor(conv, peer.ID, msg, &sender)
	if err != nil {
		return err
	}
	added, err := c.Store.InsertMuxChatIncoming(ctx, item, msg.ID, digest)
	if err == nil && added {
		// Direct chats notify via the normal chat event. The sink applies the current
		// profile, mute and person blocking rules.
		(*sink)(c).ItemAdded(ctx, item, true)
	}
	return err
}

// errMuxChatAttachmentGone marks a queued attachment whose saved file can no longer be sent.
var errMuxChatAttachmentGone = errors.New("the queued attachment is unavailable")

func (c *Core) nextMuxChat(ctx context.Context, peer string) (*devicesync.ChatMessage, error) {
	for {
		item, err := c.Store.NextMuxChatSend(ctx, muxChatAccount(peer), muxChatNative(peer))
		if err != nil || item == nil {
			return nil, err
		}
		lane, err := c.Store.CurrentPersonMultiSendLane(ctx, item.NativeID)
		if err != nil {
			return nil, err
		}
		if lane != nil {
			if err := c.validateQueuedPersonMultiSend(ctx, lane); err != nil {
				if !errors.Is(err, errPersonMultiSendUnavailable) {
					return nil, err
				}
				// A pending transport ID may already have reached the peer. If its approved
				// route changed, hold that delivery as uncertain without creating a new attempt.
				conv, statusErr := c.Store.SetItemSendStatus(ctx, item.NativeID, "uncertain", "The selected Mux chat is no longer available")
				if statusErr != nil || conv == 0 {
					return nil, statusErr
				}
				(*sink)(c).ItemChanged(ctx, conv, item.NativeID)
				continue
			}
		}
		msg, err := c.muxChatMessage(peer, item)
		if !errors.Is(err, errMuxChatAttachmentGone) {
			return msg, err
		}
		// The oldest pending item is always read first, so one that can never be sent fails here
		// and the messages queued after it still go.
		conv, statusErr := c.Store.SetItemSendStatus(ctx, item.NativeID, "failed", "The saved attachment is unavailable")
		if statusErr != nil || conv == 0 {
			return nil, err
		}
		(*sink)(c).ItemChanged(ctx, conv, item.NativeID)
	}
}

func (c *Core) muxChatMessage(peer string, item *store.Item) (*devicesync.ChatMessage, error) {
	id, ok := strings.CutPrefix(item.NativeID, muxChatItem(peer, "out", ""))
	if !ok {
		return nil, errors.New("the queued Mux chat route changed")
	}
	var content event.MessageEventContent
	if err := json.Unmarshal(item.Payload, &content); err != nil {
		return nil, err
	}
	msg := &devicesync.ChatMessage{ID: id, Time: item.TS, Body: content.Body}
	if item.BlobRef != "" {
		uri := c.blobs.URI(item.BlobRef)
		name := content.FileName
		if name == "" {
			name, msg.Body = msg.Body, ""
		}
		if content.URL != uri || !devicesync.ValidChatFilename(name) {
			return nil, errMuxChatAttachmentGone
		}
		path, err := c.blobs.PathFor(uri)
		if err != nil {
			return nil, errMuxChatAttachmentGone
		}
		data, err := readMuxChatFile(path)
		if err != nil {
			return nil, err
		}
		msg.Attachment = &devicesync.ChatAttachment{Name: name, Hash: item.BlobRef, Data: data}
	}
	if !msg.Valid() {
		return nil, errors.New("the queued Mux message is invalid")
	}
	return msg, nil
}

func (c *Core) acknowledgeMuxChat(ctx context.Context, peer, id string) error {
	native := muxChatItem(peer, "out", id)
	conv, err := c.Store.SetItemSendStatus(ctx, native, "delivered", "")
	if err == nil && conv != 0 {
		(*sink)(c).ItemChanged(ctx, conv, native)
	}
	return err
}
