package devicesync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type chatFixture struct {
	mu         sync.Mutex
	pending    *ChatMessage
	received   map[string]ChatMessage
	attempts   int
	ackBlocked atomic.Bool
	ackBarrier chan struct{}
}

func (f *chatFixture) options() *ChatOptions {
	return &ChatOptions{
		Next: func(context.Context, string) (*ChatMessage, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.pending, nil
		},
		Receive: func(_ context.Context, _ Peer, m ChatMessage) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.received == nil {
				f.received = make(map[string]ChatMessage)
			}
			f.received[m.ID] = m
			f.attempts++
			return nil
		},
		Acknowledge: func(ctx context.Context, _, id string) error {
			if f.ackBlocked.Load() {
				if f.ackBarrier != nil {
					select {
					case <-f.ackBarrier:
					case <-ctx.Done():
					}
				}
				return errors.New("fixture acknowledgement write failed")
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.pending == nil || f.pending.ID != id {
				return errors.New("wrong fixture acknowledgement")
			}
			f.pending = nil
			return nil
		},
	}
}

func TestMessagesOnlyLinkCannotPullHistoryAndResumesSameDelivery(t *testing.T) {
	aProjection := testHistory("desktop private history")
	bProjection := testHistory("phone private history")
	aChat, bChat := &chatFixture{ackBarrier: make(chan struct{})}, &chatFixture{}
	a := aProjection.openWithChat(t, aChat.options())
	b := bProjection.openWithChat(t, bChat.options())
	invite, err := a.InviteFor("Fixture desktop", testAddress, PurposeMessages)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := b.Preview(invite.Invite)
	if err != nil || preview.Purpose != PurposeMessages {
		t.Fatalf("messages-only purpose was not signed: %+v, %v", preview, err)
	}
	remote, err := b.Pair(t.Context(), "Fixture phone", invite.Invite, testAddress)
	if err != nil || remote.Purpose != PurposeMessages {
		t.Fatalf("pair: %+v, %v", remote, err)
	}
	target := a.Status().Peers[0]
	var never Batch[string]
	b.mu.Lock()
	peer := b.peers[remote.ID].peerRecord
	identity := b.identity
	b.mu.Unlock()
	if err := b.peerCall(t.Context(), identity, peer, historyPath, historyQuery{}, &never, maxBatchBytes); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("messages-only peer could pull private history: %v", err)
	}
	if aProjection.count(target.ID) != 0 || bProjection.count(remote.ID) != 0 {
		t.Fatal("messages-only link copied private records")
	}

	await(t, func() bool {
		return a.Status().Peers[0].Connected && b.Status().Peers[0].Connected
	})
	a.mu.Lock()
	version := a.saved.Version
	a.mu.Unlock()
	if version != scopedStateVersion {
		t.Fatal("messages-only trust would be readable by an unscoped build")
	}

	bytesSent := []byte{1, 4, 2}
	sum := sha256.Sum256(bytesSent)
	msg := ChatMessage{ID: strings.Repeat("a", 32), Body: "Fixture caption", Time: time.Now().UnixMilli(),
		Attachment: &ChatAttachment{Name: "test.png", Hash: hex.EncodeToString(sum[:]), Data: bytesSent}}
	aChat.ackBlocked.Store(true)
	aChat.mu.Lock()
	aChat.pending = &msg
	aChat.mu.Unlock()
	if err := a.Sync(target.ID); err != nil {
		t.Fatal(err)
	}
	await(t, func() bool {
		bChat.mu.Lock()
		defer bChat.mu.Unlock()
		return bChat.attempts == 1 && a.Status().Peers[0].ChatSending
	})
	close(aChat.ackBarrier)
	await(t, func() bool { return !a.Status().Peers[0].ChatSending })
	aChat.mu.Lock()
	if aChat.pending == nil {
		t.Error("failed receipt must leave a durable pending message without an active send")
	}
	aChat.mu.Unlock()
	a.Close()
	aChat.ackBlocked.Store(false)
	a = aProjection.openWithChat(t, aChat.options())
	await(t, func() bool {
		aChat.mu.Lock()
		defer aChat.mu.Unlock()
		return aChat.pending == nil
	})
	bChat.mu.Lock()
	received, count, attempts := bChat.received[msg.ID], len(bChat.received), bChat.attempts
	bChat.mu.Unlock()
	if count != 1 || attempts != 2 || received.Body != msg.Body || received.Attachment == nil ||
		!bytes.Equal(received.Attachment.Data, bytesSent) || received.Attachment.Hash != msg.Attachment.Hash {
		t.Fatalf("restart delivered %d distinct records in %d attempts", count, attempts)
	}
	historyInvite, err := a.Invite("Fixture desktop", testAddress)
	if err != nil {
		t.Fatal(err)
	}
	both, err := b.Pair(t.Context(), "Fixture phone", historyInvite.Invite, testAddress)
	if err != nil || both.Purpose != purposeBoth || a.Status().Peers[0].Purpose != purposeBoth {
		t.Fatalf("separately granted history did not extend the same pair: %+v, %v", both, err)
	}
	await(t, func() bool {
		return aProjection.count(target.ID) == 1 && bProjection.count(remote.ID) == 1
	})
	// Direct text can still go back the other way after adding permission to sync.
	reply := ChatMessage{ID: strings.Repeat("b", 32), Body: "Fixture reply", Time: time.Now().UnixMilli()}
	bChat.mu.Lock()
	bChat.pending = &reply
	bChat.mu.Unlock()
	if err := b.Sync(remote.ID); err != nil {
		t.Fatal(err)
	}
	await(t, func() bool {
		aChat.mu.Lock()
		defer aChat.mu.Unlock()
		return aChat.received[reply.ID].Body == reply.Body
	})
	if err := a.Unpair(target.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.MessagingPeer(target.ID); ok {
		t.Fatal("removed device retained messaging permission")
	}
	var response chatResponse
	if err := b.peerCall(t.Context(), identity, peer, messagePath, msg, &response, 4096); !errors.Is(err, ErrUntrusted) && !errors.Is(err, ErrUnavailable) {
		t.Fatalf("receiver no longer permits this device: %v", err)
	}
}

func TestHistoryLinkCannotDeliverDirectChat(t *testing.T) {
	aChat, bChat := &chatFixture{}, &chatFixture{}
	a := testHistory("private item").openWithChat(t, aChat.options())
	b := testHistory().openWithChat(t, bChat.options())
	preview, _ := pairedFixtures(t, a, b)
	b.mu.Lock()
	peer, identity := b.peers[preview.Fingerprint].peerRecord, b.identity
	b.mu.Unlock()
	var response chatResponse
	msg := ChatMessage{ID: strings.Repeat("b", 32), Body: "not authorized", Time: time.Now().UnixMilli()}
	if err := b.peerCall(t.Context(), identity, peer, messagePath, msg, &response, 4096); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("history-only peer sent an unauthorized direct chat: %v", err)
	}
}

func TestCombinedPairReportsDirectChatAndHistoryHealthIndependently(t *testing.T) {
	aData, bData := testHistory(), testHistory("initial ordinary message")
	bData.progress = "caught_up"
	aChat, bChat := &chatFixture{}, &chatFixture{}
	bOptions := bChat.options()
	receive := bOptions.Receive
	var rejectChat atomic.Bool
	bOptions.Receive = func(ctx context.Context, peer Peer, message ChatMessage) error {
		if rejectChat.Load() {
			return errors.New("fixture could not accept direct chat")
		}
		return receive(ctx, peer, message)
	}
	a, b := aData.openWithChat(t, aChat.options()), bData.openWithChat(t, bOptions)
	pairDefaultFollowupFixtures(t, a, b)
	bID := a.Status().Peers[0].ID
	await(t, func() bool {
		_, online := a.OnlineMessagingPeer(bID)
		return online && aData.count(bID) == 1
	})

	rejectChat.Store(true)
	bData.add("ordinary history after a failed direct chat")
	aChat.mu.Lock()
	aChat.pending = &ChatMessage{ID: strings.Repeat("a", 32), Body: "Fixture", Time: time.Now().UnixMilli()}
	aChat.mu.Unlock()
	if err := a.Sync(bID); err != nil {
		t.Fatal(err)
	}
	await(t, func() bool {
		return a.Status().Peers[0].ChatError == "chat_unavailable" && aData.count(bID) == 2
	})
	peer, online := a.OnlineMessagingPeer(bID)
	if online || !peer.Connected || peer.ReceivingHistory != "caught_up" || peer.Error != "" {
		t.Fatalf("failed direct chat misreported ordinary history or live messaging: %+v", peer)
	}

	rejectHistory := func(context.Context) error { return errors.New("fixture ordinary source is unavailable") }
	bData.block.Store(&rejectHistory)
	rejectChat.Store(false)
	if err := a.Sync(bID); err != nil {
		t.Fatal(err)
	}
	await(t, func() bool {
		peer, online := a.OnlineMessagingPeer(bID)
		aChat.mu.Lock()
		defer aChat.mu.Unlock()
		return online && peer.Connected && peer.Error == incompatibleState &&
			peer.ReceivingHistory == "" && aChat.pending == nil
	})
}

func TestCombinedInvitationGrantsHistoryAndDirectMessagesBothWays(t *testing.T) {
	desktopHistory, phoneHistory := testHistory("fixture desktop history"), testHistory("fixture phone history")
	desktopChat, phoneChat := &chatFixture{}, &chatFixture{}
	desktop := desktopHistory.openWithChat(t, desktopChat.options())
	phone := phoneHistory.openWithChat(t, phoneChat.options())
	invite, err := desktop.InviteFor("Fixture desktop", testAddress, purposeBoth)
	if err != nil || invite.Purpose != purposeBoth {
		t.Fatalf("combined invitation: %+v, %v", invite, err)
	}
	preview, err := phone.Preview(invite.Invite)
	if err != nil || preview.Purpose != purposeBoth || preview.Fingerprint != invite.Fingerprint {
		t.Fatalf("combined preview: %+v, %v", preview, err)
	}
	if len(desktop.Status().Peers) != 0 || len(phone.Status().Peers) != 0 {
		t.Fatal("preview granted permissions before pairing")
	}
	desktopPeer, err := phone.Pair(t.Context(), "Fixture phone", invite.Invite, testAddress)
	if err != nil || desktopPeer.ID != preview.Fingerprint || desktopPeer.Purpose != purposeBoth {
		t.Fatalf("pair with verified combined scope: %+v, %v", desktopPeer, err)
	}
	desktopStatus := desktop.Status()
	if desktopStatus.InviteActive || len(desktopStatus.Peers) != 1 || desktopStatus.Peers[0].Purpose != purposeBoth {
		t.Fatalf("combined invite was not consumed by the exact peer: %+v", desktopStatus)
	}
	phonePeer := desktopStatus.Peers[0]
	await(t, func() bool {
		return desktopHistory.count(phonePeer.ID) == 1 && phoneHistory.count(desktopPeer.ID) == 1
	})
	desktopMsg := ChatMessage{ID: strings.Repeat("a", 32), Body: "Fixture desktop message", Time: time.Now().UnixMilli()}
	phoneMsg := ChatMessage{ID: strings.Repeat("b", 32), Body: "Fixture phone message", Time: time.Now().UnixMilli()}
	desktopChat.mu.Lock()
	desktopChat.pending = &desktopMsg
	desktopChat.mu.Unlock()
	phoneChat.mu.Lock()
	phoneChat.pending = &phoneMsg
	phoneChat.mu.Unlock()
	if err := desktop.Sync(phonePeer.ID); err != nil {
		t.Fatal(err)
	}
	if err := phone.Sync(desktopPeer.ID); err != nil {
		t.Fatal(err)
	}
	await(t, func() bool {
		desktopChat.mu.Lock()
		defer desktopChat.mu.Unlock()
		phoneChat.mu.Lock()
		defer phoneChat.mu.Unlock()
		return desktopChat.pending == nil && phoneChat.pending == nil &&
			desktopChat.received[phoneMsg.ID].Body == phoneMsg.Body && phoneChat.received[desktopMsg.ID].Body == desktopMsg.Body
	})
}

func TestOwnDeviceChatGrantsFollowVerifiedPairingAndRevocation(t *testing.T) {
	desktopHistory := testHistory()
	desktopChat := (&chatFixture{}).options()
	var mu sync.Mutex
	var reported []string
	update := func(peers []string) {
		mu.Lock()
		defer mu.Unlock()
		reported = slices.Clone(peers)
	}
	check := func(expected ...string) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if !slices.Equal(reported, expected) {
			t.Fatal("own-device grants did not match the committed pairing scopes")
		}
	}
	desktop := desktopHistory.openWithOwnDeviceChats(t, desktopChat, nil, update)
	for _, purpose := range []string{"", PurposeMessages, purposeBoth} {
		other := testHistory().openWithChat(t, (&chatFixture{}).options())
		invite, err := desktop.InviteFor("Example desktop", testAddress, purpose)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := other.Preview(invite.Invite); err != nil {
			t.Fatal(err)
		}
		check()
		if _, err = other.Pair(t.Context(), "Example peer", invite.Invite, testAddress); err != nil {
			t.Fatal(err)
		}
		if purpose != purposeBoth {
			check()
		}
	}
	var peerID string
	for _, peer := range desktop.Status().Peers {
		if peer.Purpose == purposeBoth {
			peerID = peer.ID
		}
	}
	if peerID == "" {
		t.Fatal("combined pairing was not saved")
	}
	check(peerID)
	desktop.Close()
	desktop = desktopHistory.openWithOwnDeviceChats(t, desktopChat, nil, update)
	check(peerID)
	desktopHistory.failSave.Store(true)
	if err := desktop.Unpair(peerID); err == nil {
		t.Fatal("revocation unexpectedly persisted despite a storage failure")
	}
	check(peerID)
	desktopHistory.failSave.Store(false)
	if err := desktop.Unpair(peerID); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestOwnDeviceChatStartupRejectsInvalidSavedTrust(t *testing.T) {
	cert, seed, err := newIdentity()
	if err != nil {
		t.Fatal(err)
	}
	pin := strings.Repeat("a", 64)
	saved := savedState{Version: scopedStateVersion, Cert: cert, Seed: seed, Port: 7779, Peers: []peerRecord{
		{ID: pin, Name: "Example laptop", Address: "192.168.1.40:7780", Purpose: purposeBoth},
		{ID: strings.Repeat("b", 64), Name: "Example recipient", Address: "192.168.1.41:7781", Purpose: PurposeMessages},
	}}
	read := func() ([]string, error) {
		raw, err := json.Marshal(saved)
		if err != nil {
			t.Fatal(err)
		}
		return VerifiedOwnDeviceChatPins(raw)
	}
	if peers, err := read(); err != nil || !slices.Equal(peers, []string{pin}) {
		t.Fatalf("valid combined local pairing did not seed ownership: %v", err)
	}
	saved.Peers[1].ID = pin
	if peers, err := read(); err == nil || len(peers) != 0 {
		t.Fatal("invalid saved pairing state supplied an ownership default")
	}
}

func TestMuxMessageAttachmentValidation(t *testing.T) {
	data := []byte("file")
	hash := sha256.Sum256(data)
	valid := ChatMessage{ID: strings.Repeat("a", 32), Time: 1, Attachment: &ChatAttachment{Name: "file.txt",
		Hash: hex.EncodeToString(hash[:]), Data: data}}
	if !valid.Valid() {
		t.Fatal("rejected valid attachment")
	}
	for _, name := range []string{"../file", "..", "path\\file", "file\n.txt", " file"} {
		bad := *valid.Attachment
		bad.Name = name
		message := valid
		message.Attachment = &bad
		if message.Valid() {
			t.Errorf("accepted non-filename %q", name)
		}
	}
	changed := *valid.Attachment
	changed.Data = []byte("replaced")
	valid.Attachment = &changed
	if valid.Valid() {
		t.Fatal("accepted bytes that don't match the attachment hash")
	}
}
