package api

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"most/core/store"
)

const messageExpiryPoll = time.Minute

type messageExpiryParams struct {
	ConversationID int64  `json:"conversation_id"`
	AccountID      string `json:"account_id"`
	ProfileID      string `json:"profile_id"`
	DurationMS     *int64 `json:"duration_ms"`
}

func canSetMessageExpiry(conv *store.Conversation) bool {
	return conv != nil && conv.AccountID != "" && conv.NativeID != "" && !conv.ArchiveReadOnly && !conv.Request &&
		(conv.Kind == "dm" || conv.Kind == "group") && !muxAIConversation(conv)
}

func (c *Core) setMessageExpiry(params json.RawMessage) (store.MessageExpiry, error) {
	p, err := parse[messageExpiryParams](params)
	if err != nil {
		return store.MessageExpiry{}, err
	}
	if p.DurationMS == nil {
		return store.MessageExpiry{}, errors.New("message expiry duration is required")
	}
	if err = c.checkCompareProfile(c.ctx, p.ProfileID); err != nil {
		return store.MessageExpiry{}, err
	}
	conv, err := c.reads.GetConversation(c.ctx, p.ConversationID)
	if err != nil {
		return store.MessageExpiry{}, err
	}
	if !canSetMessageExpiry(conv) || conv.AccountID != p.AccountID {
		return store.MessageExpiry{}, errors.New("this chat cannot change message expiry")
	}
	if err = c.chatSendAccess(conv, p.ProfileID); err != nil {
		return store.MessageExpiry{}, err
	}
	policy, err := c.Store.SetMessageExpiry(c.ctx, conv, p.ProfileID, *p.DurationMS)
	if err == nil {
		select {
		case c.messageExpiryWake <- struct{}{}:
		default:
		}
	}
	return policy, err
}

// Expire any deadlines the process missed before admitting reads or starting provider workers.
func (c *Core) catchUpMessageExpiry(ctx context.Context) error {
	for {
		// The write pool starts an immediate transaction even for an empty batch.
		// Check the deadline on the read pool so unrelated writers cannot delay startup.
		deadline, _, err := c.reads.NextMessageExpiry(ctx)
		at := time.Now().UnixMilli()
		if err != nil || deadline == 0 || deadline > at {
			return err
		}
		if _, _, err := c.Store.ExpireDueMessages(ctx, at); err != nil {
			return err
		}
	}
}

func (c *Core) startMessageExpiry() {
	c.messageExpiryWake = make(chan struct{}, 1)
	c.messageExpiryWG.Add(1)
	go func() {
		defer c.messageExpiryWG.Done()
		for c.ctx.Err() == nil {
			if !c.waitMessageExpiry() {
				return
			}
		}
	}()
}

func (c *Core) waitMessageExpiry() bool {
	deadline, enabled, err := c.reads.NextMessageExpiry(c.ctx)
	at := time.Now().UnixMilli()
	if err == nil && deadline != 0 && deadline <= at {
		var conversations []int64
		conversations, _, err = c.Store.ExpireDueMessages(c.ctx, at)
		if err == nil {
			for _, id := range conversations {
				c.publish(map[string]any{"type": "item.changed", "conversation_id": id})
			}
			return true
		}
	}
	var timer *time.Timer
	var wakeAt <-chan time.Time
	switch {
	case err != nil:
		if c.ctx.Err() == nil {
			c.log.Warn().Msg("Message expiry will retry")
		}
		timer = time.NewTimer(messageExpiryPoll)
	case deadline != 0:
		delay := time.Until(time.UnixMilli(deadline))
		if enabled {
			delay = min(delay, messageExpiryPoll)
		}
		timer = time.NewTimer(delay)
	case enabled:
		// A provider may write a new deadline. A single cheap read covers all chat sources.
		timer = time.NewTimer(messageExpiryPoll)
	}
	if timer != nil {
		defer timer.Stop()
		wakeAt = timer.C
	}
	select {
	case <-c.ctx.Done():
		return false
	case <-c.messageExpiryWake:
	case <-wakeAt:
	}
	return true
}
