package api

import (
	"net/url"
	"regexp"
	"strings"

	"maunium.net/go/mautrix/id"

	"most/core/localmx"
	"most/core/store"
)

// Open in app (requests.md "Open in app"): a link to the exact thread or person, from the IDs most
// already holds. An empty link means the network has none to build.

var (
	allDigits    = regexp.MustCompile(`^[0-9]+$`)
	safeHandle   = regexp.MustCompile(`^[A-Za-z0-9._]+$`)
	linkedInConv = regexp.MustCompile(`^urn:li:msg_conversation:\(urn:li:fsd_profile:[^,]+,([^)]+)\)$`)
)

// requestLink builds the Open in app link of a chat request from its portal ID and its other
// participant.
func requestLink(network, portalID string, peer store.Peer) string {
	switch network {
	case "messenger":
		if allDigits.MatchString(portalID) {
			return "https://www.messenger.com/t/" + portalID
		}
		// An end-to-end encrypted thread's portal is a WhatsApp-style JID; m.me takes the person.
		if allDigits.MatchString(peer.NativeID) {
			return "https://m.me/" + peer.NativeID
		}
	case "instagram":
		if peer.Handle != "" && safeHandle.MatchString(peer.Handle) {
			return "https://ig.me/m/" + peer.Handle
		}
		if allDigits.MatchString(portalID) {
			return "https://www.instagram.com/direct/t/" + portalID + "/"
		}
	case "linkedin":
		if m := linkedInConv.FindStringSubmatch(portalID); m != nil {
			return "https://www.linkedin.com/messaging/thread/" + url.PathEscape(m[1]) + "/"
		}
		if peer.NativeID != "" {
			return "https://www.linkedin.com/in/" + url.PathEscape(peer.NativeID) + "/"
		}
	case "x":
		if portalID != "" && !strings.ContainsAny(portalID, "/?#") {
			return "https://x.com/messages/" + url.PathEscape(portalID)
		}
	case "discord":
		if allDigits.MatchString(portalID) {
			return "https://discord.com/channels/@me/" + portalID
		}
	case "whatsapp":
		phone := strings.TrimPrefix(peer.Phone, "+")
		if phone == "" {
			// A phone-number JID's user part is the number; a LID is not.
			if user, server, ok := strings.Cut(peer.NativeID, "@"); ok && server == "s.whatsapp.net" {
				phone = user
			} else if !ok {
				phone = peer.NativeID
			}
		}
		if allDigits.MatchString(phone) {
			return "https://wa.me/" + phone
		}
	case "telegram":
		if peer.Handle != "" && safeHandle.MatchString(peer.Handle) {
			return "https://t.me/" + peer.Handle
		}
		if allDigits.MatchString(peer.NativeID) {
			return "tg://user?id=" + peer.NativeID
		}
	}
	return ""
}

// conversationRequestLink is requestLink for a stored chat.
func (c *Core) conversationRequestLink(conv *store.Conversation) string {
	_, key, ok := localmx.ParseRoomID(id.RoomID(conv.NativeID))
	if !ok {
		return ""
	}
	peers, err := c.Store.ConversationPeers(c.ctx, conv.ID, string(key.Receiver))
	if err != nil {
		return ""
	}
	var peer store.Peer
	if len(peers) > 0 {
		peer = peers[0]
	}
	return requestLink(conv.Network, string(key.ID), peer)
}
