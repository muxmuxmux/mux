package people

import (
	"context"
	"maps"
)

const muxChatIdentityNetwork = "muxchat"

// SetOwnMuxDevicePeers updates the current authenticated own-device grants in memory. Pairing
// supplies the certificate pins. This function performs no Store access.
func (e *Engine) SetOwnMuxDevicePeers(peerIDs []string) bool {
	next := make(map[string]bool, len(peerIDs))
	for _, id := range peerIDs {
		next[id] = true
	}
	previous := e.ownMuxDevicePeers.Swap(&next)
	if previous == nil {
		return len(next) != 0
	}
	return !maps.Equal(*previous, next)
}

// OwnMuxChat checks the saved combined grant against the exact local conversation and member.
// The user's local Not me decision takes precedence.
func (e *Engine) OwnMuxChat(ctx context.Context, peer string) (bool, error) {
	peers := e.ownMuxDevicePeers.Load()
	if peers == nil || !(*peers)[peer] {
		return false, nil
	}
	return e.exactOwnMuxChat(ctx, peer)
}

func (e *Engine) exactOwnMuxChat(ctx context.Context, peer string) (bool, error) {
	account := muxChatIdentityNetwork + ":" + peer
	var exact bool
	err := e.s.DB.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM most_conversation c
		JOIN most_account a ON a.id=c.account_id AND a.network='muxchat' AND a.kind='chat'
		JOIN most_conversation_identity ci ON ci.conversation_id=c.id
		JOIN most_identity i ON i.id=ci.identity_id AND i.network='muxchat' AND i.native_id=?
		WHERE c.account_id=? AND c.native_id=? AND c.kind='dm'
		AND NOT EXISTS(SELECT 1 FROM most_conversation_identity other WHERE other.conversation_id=c.id AND other.identity_id<>ci.identity_id)
		AND NOT EXISTS(SELECT 1 FROM most_request_chat r WHERE r.conversation_id=c.id)
		AND NOT EXISTS(SELECT 1 FROM most_self_identity mark WHERE mark.network=i.network AND mark.native_id=i.native_id AND mark.state=?)
	)`, peer, account, account+"/dm", SelfNotMine).Scan(&exact)
	return exact, err
}

func (e *Engine) ownMuxChats(ctx context.Context) (map[string]bool, error) {
	peers := e.ownMuxDevicePeers.Load()
	if peers == nil || len(*peers) == 0 {
		return nil, nil
	}
	own := map[string]bool{}
	for peer := range *peers {
		exact, err := e.exactOwnMuxChat(ctx, peer)
		if err != nil {
			return nil, err
		}
		if exact {
			own[peer] = true
		}
	}
	return own, nil
}
