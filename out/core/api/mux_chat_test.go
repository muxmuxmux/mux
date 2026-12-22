package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"maunium.net/go/mautrix/event"

	"most/core/devicesync"
	"most/core/people"
	"most/core/store"
)

func TestOwnDeviceMuxChatsJoinMeWithoutSharingRoutesOrMessageState(t *testing.T) {
	c, events := newBareCore(t)
	ctx := t.Context()
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: "telegram:fixture", Network: "telegram", Kind: "chat", LoginID: "fixture-owner"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Store.EnsureIdentity(ctx, "telegram", "fixture-owner", ""); err != nil {
		t.Fatal(err)
	}
	var peers []devicesync.Peer
	var convs []*store.Conversation
	var identities []int64
	for _, pin := range []string{strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)} {
		peer := devicesync.Peer{ID: pin, Name: "Example device", Purpose: devicesync.PurposeMessages}
		conv, identity, err := c.openMuxChat(ctx, peer)
		if err != nil {
			t.Fatal(err)
		}
		peers, convs, identities = append(peers, peer), append(convs, conv), append(identities, identity)
	}
	if _, _, err := c.people.Merge(ctx, nil, []int64{identities[0], identities[2]}); err != nil {
		t.Fatal(err)
	}
	badPin := strings.Repeat("f", 64)
	badAccount := muxChatAccount(badPin)
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: badAccount, Network: muxChatNetwork, Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	badIdentity, _, err := c.Store.EnsureIdentity(ctx, muxChatNetwork, badPin, "")
	if err != nil {
		t.Fatal(err)
	}
	wrongChat, _, err := c.Store.EnsureConversation(ctx, badAccount+"/wrong", badAccount, "dm")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.AddConversationIdentity(ctx, wrongChat, badIdentity); err != nil {
		t.Fatal(err)
	}
	c.people.SetOwnMuxDevicePeers([]string{peers[0].ID, peers[1].ID, badPin})
	if _, err := c.people.Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	incoming := devicesync.ChatMessage{ID: strings.Repeat("d", 32), Body: "Fixture from a paired device", Time: c.now().UnixMilli()}
	if err := c.receiveMuxChat(ctx, peers[0], incoming); err != nil {
		t.Fatal(err)
	}
	peopleIDs, err := c.Store.SelfPersonIDs(ctx)
	if err != nil || len(peopleIDs) != 1 {
		t.Fatalf("expected one Me person: %v", err)
	}
	me := peopleIDs[0]
	checkMe := func(id int64, want bool) *store.Conversation {
		t.Helper()
		conv, err := c.Store.GetConversation(ctx, id)
		if err != nil || conv == nil {
			t.Fatalf("lost saved Mux conversation: %v", err)
		}
		inMe := conv.ThreadKind == people.ThreadPerson && conv.ThreadPersonID != nil && *conv.ThreadPersonID == me
		if inMe != want {
			t.Fatalf("wrong Me placement for conversation %d", id)
		}
		return conv
	}
	first := checkMe(convs[0].ID, true)
	checkMe(convs[1].ID, true)
	checkMe(convs[2].ID, false)
	checkMe(wrongChat, false)
	channels, _, err := c.Store.PersonConversations(ctx, me)
	if err != nil || len(channels) != 2 || !slices.ContainsFunc(channels, func(conv *store.Conversation) bool {
		return conv.AccountID == muxChatAccount(peers[1].ID) && conv.NativeID == muxChatNative(peers[1].ID)
	}) {
		t.Fatalf("exact sibling chats did not stay independently addressable under Me: %v", err)
	}
	if first.AccountID != muxChatAccount(peers[0].ID) || first.NativeID != muxChatNative(peers[0].ID) || first.UnreadCount != 1 {
		t.Fatal("grouping changed the exact Mux route or unread count")
	}
	item, err := c.Store.ItemByNativeID(ctx, muxChatItem(peers[0].ID, "in", incoming.ID))
	if err != nil || item == nil || item.FromMe || item.ConversationID != first.ID || item.SendStatus != "" {
		t.Fatalf("grouping changed incoming delivery or direction: %v", err)
	}
	if err := c.receiveMuxChat(ctx, peers[0], incoming); err != nil || checkMe(first.ID, true).UnreadCount != 1 {
		t.Fatalf("grouping changed replay handling: %v", err)
	}
	var matchingNotifications int
	for _, event := range events() {
		incomingItem, _ := event["item"].(map[string]any)
		if event["type"] != "item.added" || incomingItem["id"] != float64(item.ID) {
			continue
		}
		matchingNotifications++
		if event["notify"] != true || event["system_allowed"] != true || event["delivery"] != "loud" {
			t.Fatal("an unmuted own-device chat in Global lost its normal notification policy")
		}
	}
	if matchingNotifications != 1 {
		t.Fatalf("own-device receive and replay emitted %d incoming events, wanted one", matchingNotifications)
	}
	if _, err := c.people.MarkSelfRef(ctx, people.Ref{Network: muxChatNetwork, NativeID: peers[1].ID}, people.SelfNotMine); err != nil {
		t.Fatal(err)
	}
	checkMe(convs[1].ID, false)
	c.people.SetOwnMuxDevicePeers([]string{peers[1].ID})
	if _, err := c.people.Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	checkMe(first.ID, false)
	checkMe(convs[1].ID, false)
	checkMe(convs[2].ID, false)
	if _, err := c.sendComposerText(first.ID, store.EverythingProfile, "Do not send", "", false, first.AccountID); err == nil {
		t.Fatal("an unpaired historical chat acquired a send route")
	}
	if _, ok := c.muxChatPeer(checkMe(convs[2].ID, false)); ok {
		t.Fatal("contact grouping granted trust for a message-only fixture")
	}
}

func TestMuxChatStoresVerifiedPhotoAndSuppressesReplay(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := t.Context()
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(picture.Bytes())
	peer := devicesync.Peer{ID: strings.Repeat("a", 64), Name: "Fixture phone", Purpose: devicesync.PurposeMessages}
	msg := devicesync.ChatMessage{ID: strings.Repeat("b", 32), Body: "An example photo", Time: time.Now().UnixMilli(),
		Attachment: &devicesync.ChatAttachment{Name: "fixture.png", Hash: hex.EncodeToString(hash[:]), Data: picture.Bytes()}}
	if err := c.receiveMuxChat(ctx, peer, msg); err != nil {
		t.Fatal(err)
	}
	native := muxChatItem(peer.ID, "in", msg.ID)
	item, err := c.Store.ItemByNativeID(ctx, native)
	if err != nil || item == nil || item.FromMe || item.BlobRef != msg.Attachment.Hash {
		t.Fatalf("did not store received Mux attachment: %+v %v", item, err)
	}
	var content event.MessageEventContent
	if err := json.Unmarshal(item.Payload, &content); err != nil || content.MsgType != event.MsgImage ||
		content.Body != msg.Body || content.FileName != msg.Attachment.Name {
		t.Fatalf("ordinary timeline photo projection: %+v %v", content, err)
	}
	path, err := c.blobs.PathFor(content.URL)
	if err != nil {
		t.Fatal(err)
	}
	if actual, err := os.ReadFile(path); err != nil || !bytes.Equal(actual, picture.Bytes()) {
		t.Fatalf("verified local photo bytes missing: %v", err)
	}
	if err := c.Store.DeleteItem(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := c.receiveMuxChat(ctx, peer, msg); err != nil {
		t.Fatal(err)
	}
	if item, err := c.Store.ItemByNativeID(ctx, native); err != nil || item != nil {
		t.Fatalf("replay created a removed message: %+v %v", item, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("replay restored discarded file bytes")
	}
	msg.Body = "changed"
	if err := c.receiveMuxChat(ctx, peer, msg); err == nil {
		t.Fatal("a different body reused an acknowledged ID")
	}
}

func TestMuxChatReadsOnlyItsPendingOutboxAndAcknowledges(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := t.Context()
	peer := devicesync.Peer{ID: strings.Repeat("c", 64), Name: "Fixture phone", Purpose: devicesync.PurposeMessages}
	conv, _, err := c.openMuxChat(ctx, peer)
	if err != nil {
		t.Fatal(err)
	}
	message := devicesync.ChatMessage{ID: strings.Repeat("d", 32), Body: "only this peer", Time: time.Now().UnixMilli()}
	item, err := c.muxChatItemFor(conv, peer.ID, message, nil)
	if err != nil {
		t.Fatal(err)
	}
	// A queued item is part of normal chat history, even while its peer has no active route.
	if ok, err := c.Store.InsertItem(ctx, item, false); err != nil || !ok {
		t.Fatalf("queue text: %v %v", ok, err)
	}
	if other, err := c.nextMuxChat(ctx, strings.Repeat("f", 64)); err != nil || other != nil {
		t.Fatalf("another peer could read queued text: %+v %v", other, err)
	}
	pending, err := c.nextMuxChat(ctx, peer.ID)
	if err != nil || pending == nil || pending.ID != message.ID || pending.Body != message.Body {
		t.Fatalf("exact pending chat read: %+v %v", pending, err)
	}
	if err := c.acknowledgeMuxChat(ctx, peer.ID, message.ID); err != nil {
		t.Fatal(err)
	}
	after, err := c.Store.GetItem(ctx, item.ID)
	if err != nil || after == nil || after.SendStatus != "delivered" {
		t.Fatalf("recipient confirmation was not recorded: %+v %v", after, err)
	}
	if queued, err := c.nextMuxChat(ctx, peer.ID); err != nil || queued != nil {
		t.Fatalf("settled message remained queued: %+v %v", queued, err)
	}
	if _, err := c.sendComposerText(conv.ID, store.EverythingProfile, "do not send", "", false, conv.AccountID); err == nil {
		t.Fatal("unlinked chat acquired an outbound route")
	}
}
