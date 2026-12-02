package api

import (
	"strings"
	"testing"

	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/localmx"
	"most/core/store"
)

// channel.features' send flag mirrors channel.send's dispatch, so a suggested reply is offered only
// where the composer's Send would deliver it, and every other chat names a specific reason
// (views.md "Composer", suggested-replies.md "Where learned suggestions appear").
func TestTextSendStateNamesEveryChatType(t *testing.T) {
	c, _ := newBareCore(t)
	conv := func(network, accountID, nativeID, kind string) int64 {
		t.Helper()
		if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: accountID, Network: network, Kind: "chat", State: "CONNECTED"}); err != nil {
			t.Fatal(err)
		}
		id, _, err := c.Store.EnsureConversation(c.ctx, nativeID, accountID, kind)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	room := func(network string) string {
		return string(localmx.RoomIDFor(network, networkid.PortalKey{ID: "alice", Receiver: "fixture"}))
	}
	cases := []struct {
		name, network, account, native, kind string
		reason                               string
	}{
		{"iMessage", "imessage", "imessage:fixture", "imessage/chat/1", "dm", "Open Messages to send on iMessage."},
		{"Phone SMS", "androidsms", "androidsms:fixture", "androidsms/thread/+16135550101", "dm", "Open the SMS app to send a text."},
		{"Quick Share", "quickshare", "quickshare:fixture", "quickshare/device/1", "dm", "Quick Share only receives files here."},
		{"Phone", "androidcalllog", "androidcalllog:fixture", "androidcalllog/+16135550101", "dm", "Phone calls are history only. Nothing can be sent here."},
		{"Tracking", "tracking", "tracking:fixture", "tracking/1", "group", "Tracking chats only show what mux finds. Nothing can be sent here."},
		{"Calendar event", "gcal", "gcal:fixture", "gcal/event/1", "event", "A calendar event has no chat to send to."},
		{"LocalSend off", "localsend", "localsend:fixture", "localsend/peer/1", "dm", "LocalSend is off."},
		{"KDE Connect off", "kdeconnect", "kdeconnect:fixture", "kdeconnect/device/1", "dm", "KDE Connect is off."},
		{"Bitchat off", "bitchat", "bitchat:fixture", "bitchat/peer/1", "dm", "Bitchat is off."},
		{"GitHub disconnected", "github", "github:fixture", "github/example/repo/1", "group", "Not connected to GitHub."},
		{"Email account gone", "gmail", "gmail:alice@example.com", "gmail/thread/1", "email_thread", "The Gmail account of this email is not connected."},
		{"Imported LinkedIn chat", "linkedin", "linkedin:archive", "linkedin/archive/1", "dm", "This chat is read-only on LinkedIn."},
		{"WhatsApp group, bridge stopped", "whatsapp", "whatsapp:fixture", room("whatsapp"), "group", "Not connected to WhatsApp."},
		{"IRC, bridge stopped", "irc", "irc:fixture", room("irc"), "group", "Not connected to IRC."},
		{"XMPP, bridge stopped", "xmpp", "xmpp:fixture", room("xmpp"), "dm", "Not connected to XMPP."},
		{"Matrix, bridge stopped", "matrix", "matrix:fixture", room("matrix"), "dm", "Not connected to Matrix."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := c.features(conv(tc.network, tc.account, tc.native, tc.kind))
			if err != nil {
				t.Fatal(err)
			}
			if f.Send || f.SendReason != tc.reason {
				t.Fatalf("send=%v reason=%q, want false %q", f.Send, f.SendReason, tc.reason)
			}
			if strings.Contains(strings.ToLower(f.SendReason), "unavailable for sending") {
				t.Fatalf("generic reason %q", f.SendReason)
			}
		})
	}
	if f, _ := c.features(0); f.Send || f.SendReason != "This conversation no longer exists." {
		t.Fatalf("missing conversation: %+v", f)
	}
}

// Every reason the dispatch can give is a full sentence for the user.
func TestSentence(t *testing.T) {
	for in, want := range map[string]string{"": "", "LocalSend is off": "LocalSend is off.", "Done.": "Done."} {
		if got := sentence(in); got != want {
			t.Fatalf("sentence(%q) = %q, want %q", in, got, want)
		}
	}
}
