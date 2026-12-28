package api

import (
	"errors"
	"fmt"
)

type remoteImagesThreadParams struct {
	ConversationID int64  `json:"conversation_id"`
	AccountID      string `json:"account_id"`
	ProfileID      string `json:"profile_id"`
	Always         *bool  `json:"always"`
}

// remoteImagesThread manages a reader preference for an exact live email thread. It never changes
// sender approvals or allows the core to fetch remote images on behalf of the reader.
func (c *Core) remoteImagesThread(p remoteImagesThreadParams) (bool, error) {
	if err := c.checkCompareProfile(c.ctx, p.ProfileID); err != nil {
		return false, err
	}
	conv, err := c.reads.GetConversation(c.ctx, p.ConversationID)
	if err != nil {
		return false, err
	}
	if conv == nil || conv.Kind != "email_thread" || conv.ArchiveReadOnly || !isEmailNetwork(conv.Network) ||
		conv.AccountID != p.AccountID || conv.NativeID == "" {
		return false, errors.New("this email thread is no longer available")
	}
	if err := c.chatSendAccess(conv, p.ProfileID); err != nil {
		return false, err
	}
	key := fmt.Sprintf("remote_images_thread:%q:%q:%q", p.ProfileID, conv.AccountID, conv.NativeID)
	if p.Always == nil {
		value, err := c.reads.Meta(c.ctx, key)
		return err == nil && value == "1", err
	}
	value := ""
	if *p.Always {
		value = "1"
	}
	if err := c.Store.SetMeta(c.ctx, key, value); err != nil {
		return false, err
	}
	return *p.Always, nil
}
