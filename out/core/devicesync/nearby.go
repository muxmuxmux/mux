package devicesync

import "time"

// OnlineMessagingPeer reads the latest authenticated contact for an existing direct-chat grant.
func (n *Node[T]) OnlineMessagingPeer(id string) (Peer, bool) {
	peer, ok := n.MessagingPeer(id)
	return peer, ok && freshPeerConnection(peer, time.Now())
}

func freshPeerConnection(peer Peer, now time.Time) bool {
	// LastSync is recorded in seconds after a successful exchange with the pinned peer.
	age := now.Unix() - peer.LastSync
	return peer.Connected && peer.ChatError == "" && peer.LastSync > 0 && age >= 0 && age <= int64((pollInterval+syncTimeout)/time.Second)
}
