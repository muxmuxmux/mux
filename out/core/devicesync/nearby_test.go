package devicesync

import (
	"testing"
	"time"
)

func TestOnlineMessagingPeerUsesFreshAuthenticatedExchangeAndGrant(t *testing.T) {
	a := testHistory().openWithChat(t, (&chatFixture{}).options())
	b := testHistory().openWithChat(t, (&chatFixture{}).options())

	history, err := a.Invite("Fixture Mac", testAddress)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Pair(t.Context(), "Fixture phone", history.Invite, testAddress); err != nil {
		t.Fatal(err)
	}
	peerID := a.Status().Peers[0].ID
	await(t, func() bool { return a.Status().Peers[0].Connected })
	if _, ok := a.OnlineMessagingPeer(peerID); ok {
		t.Fatal("authenticated history access supplied a messaging endpoint")
	}

	messages, err := a.InviteFor("Fixture Mac", testAddress, PurposeMessages)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Pair(t.Context(), "Fixture phone", messages.Invite, testAddress); err != nil {
		t.Fatal(err)
	}
	await(t, func() bool {
		peer, ok := a.OnlineMessagingPeer(peerID)
		return ok && peer.ID == peerID && peer.Connected && peer.LastSync > 0
	})

	b.Close()
	if err := a.Sync(peerID); err != nil {
		t.Fatal(err)
	}
	await(t, func() bool { return !a.Status().Peers[0].Connected })
	if _, ok := a.OnlineMessagingPeer(peerID); ok {
		t.Fatal("failed transport exchange kept a paired peer online")
	}
	if err := a.Unpair(peerID); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.OnlineMessagingPeer(peerID); ok {
		t.Fatal("an unpaired peer remained online")
	}
}

func TestFreshPeerConnectionStopsShowingExpiredAuthentications(t *testing.T) {
	now := time.Unix(5000, 0)
	peer := Peer{Connected: true, LastSync: now.Add(-pollInterval).Unix()}
	if !freshPeerConnection(peer, now) {
		t.Fatal("the normal authentication cadence must keep the peer online")
	}
	for _, last := range []int64{0, now.Add(time.Second).Unix(), now.Add(-pollInterval - syncTimeout - time.Second).Unix()} {
		peer.LastSync = last
		if freshPeerConnection(peer, now) {
			t.Fatalf("invalid or expired timestamp supplied presence: %d", last)
		}
	}
}
