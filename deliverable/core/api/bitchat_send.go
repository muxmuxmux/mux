package api

import (
	"errors"
	"time"

	"most/core/sources/bitchat"
	"most/core/store"
)

func (c *Core) sendDirectBitchat(conv *store.Conversation, profileID, text string) (*store.Item, error) {
	node, active := c.bitchatNode()
	if node != nil && active != nil && active.AccountID == conv.AccountID {
		return c.sendBitchat(conv, text)
	}
	in := &bitchat.Inbox{Store: c.Store, Sink: (*sink)(c), AccountID: conv.AccountID}
	pieces := []string{text}
	if conv.NativeID == in.MeshConversationID() {
		if len(text) > bitchatMaxPublic {
			return nil, errors.New("a public Bitchat message holds at most 4000 bytes")
		}
	} else {
		if _, ok := in.PeerOfConversation(conv.NativeID); !ok {
			return nil, errors.New("this Bitchat conversation cannot be sent to")
		}
		pieces = bitchat.SplitPrivate(text)
	}
	ctx := store.WithChatSend(c.ctx, store.ChatSendRoute{ProfileID: profileID, NativeID: conv.NativeID, Network: conv.Network})
	now := time.Now()
	var it *store.Item
	for i, piece := range pieces {
		var err error
		it, err = in.Outgoing(ctx, conv.ID, bitchat.NewMessageID(nil), piece, now.Add(time.Duration(i)*time.Millisecond), "failed")
		if err != nil {
			return nil, err
		}
		c.setChatSendStatus(it.NativeID, "failed", "Bitchat is off")
	}
	if it == nil {
		return nil, errors.New("empty message")
	}
	(*sink)(c).ConversationChanged(c.ctx, conv.ID)
	return c.Store.GetItem(c.ctx, it.ID)
}

func (c *Core) retryBitchat(conv *store.Conversation, item *store.Item) error {
	node, in := c.bitchatNode()
	if node == nil || in == nil || in.AccountID != conv.AccountID {
		c.setChatSendStatus(item.NativeID, "failed", "Bitchat is off")
		return nil
	}
	peer, private := in.PeerOfConversation(conv.NativeID)
	if !private && conv.NativeID != in.MeshConversationID() {
		return errors.New("the original Bitchat route is unavailable")
	}
	msgID := bitchat.NewMessageID(nil)
	nativeID := in.ItemID(msgID)
	claimed, err := c.claimChatSendRetry(item, nativeID)
	if err != nil || !claimed {
		return err
	}
	if private {
		// Bitchat's own durable outbox can resume this protocol intent with the very same ID.
		node.SendPrivate(peer, msgID, item.Summary)
		return nil
	}
	echoID, err := node.SendPublic(item.Summary)
	if err != nil {
		c.setChatSendStatus(nativeID, "uncertain", "Delivery could not be confirmed")
		return nil
	}
	echoNative := in.ItemID(echoID)
	if err = c.Store.CompleteChatSendRetryWithEchoID(c.ctx, nativeID, echoNative); err != nil {
		c.setChatSendStatus(nativeID, "uncertain", "Delivery could not be confirmed")
		return err
	}
	(*sink)(c).ItemChanged(c.ctx, conv.ID, echoNative)
	return nil
}
