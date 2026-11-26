package api

import (
	"os"

	"maunium.net/go/mautrix/id"

	"most/core/sources/gmail"
	"most/core/store"
)

type emailDisplay struct {
	Avatar string          `json:"avatar,omitempty"`
	BCC    []gmail.Address `json:"bcc,omitempty"`
}

func (c *Core) emailDisplayFor(itemID int64) (emailDisplay, error) {
	item, _, err := c.emailItem(itemID)
	if err != nil {
		return emailDisplay{}, err
	}
	var display emailDisplay
	if item.FromMe {
		// Some providers strip BCC even from Sent. Never infer it from recipients or expose a
		// BCC header put into incoming mail by another sender.
		display.BCC = c.cachedOutgoingBCC(item)
	} else if item.SenderIdentityID != nil {
		display.Avatar = c.cachedEmailSenderAvatar(*item.SenderIdentityID)
	}
	return display, nil
}

func (c *Core) cachedOutgoingBCC(item *store.Item) []gmail.Address {
	if item.BlobRef == "" || !item.FromMe {
		return nil
	}
	path, err := c.blobs.PathFor(c.blobs.URI(item.BlobRef))
	if err != nil {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	return gmail.StoredBCC(file)
}

func (c *Core) cachedEmailSenderAvatar(identityID int64) string {
	isLocal := func(uri string) bool {
		if uri == "" {
			return false
		}
		_, err := c.blobs.PathFor(id.ContentURIString(uri))
		return err == nil
	}
	// PersonAvatarOfIdentity includes the chosen photo and the sender-logo policy already
	// resolved by grouping. Never fetch a sender image or website icon while rendering email.
	if avatar, err := c.Store.PersonAvatarOfIdentity(c.ctx, identityID); err == nil && isLocal(avatar) {
		return avatar
	}
	if sender, err := c.Store.GetIdentity(c.ctx, identityID); err == nil && sender != nil && isLocal(sender.Avatar) {
		return sender.Avatar
	}
	return ""
}
