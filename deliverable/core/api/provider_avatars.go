package api

import (
	"context"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/localmx"
)

const linkedinAvatarLifetime = 5 * time.Minute
const linkedinAvatarLimit = 128

type providerAvatarKey struct {
	account string
	user    networkid.UserID
}

type pendingProviderAvatar struct {
	login *bridgev2.UserLogin
	photo bridgev2.Avatar
	at    time.Time
}

func (c *Core) rememberLinkedInAvatar(target *bridgeTarget, user networkid.UserID, photo *bridgev2.Avatar) {
	if photo == nil || photo.Remove || photo.Get == nil || photo.ID == "" {
		return
	}
	now := c.now()
	c.dir.mu.Lock()
	defer c.dir.mu.Unlock()
	if c.dir.linkedinAvatars == nil {
		c.dir.linkedinAvatars = make(map[providerAvatarKey]pendingProviderAvatar)
	}
	key := providerAvatarKey{target.accountID, user}
	var oldest providerAvatarKey
	var oldestAt time.Time
	for candidate, avatar := range c.dir.linkedinAvatars {
		if now.Sub(avatar.at) >= linkedinAvatarLifetime {
			delete(c.dir.linkedinAvatars, candidate)
		} else if oldestAt.IsZero() || avatar.at.Before(oldestAt) {
			oldest, oldestAt = candidate, avatar.at
		}
	}
	if _, ok := c.dir.linkedinAvatars[key]; !ok && len(c.dir.linkedinAvatars) >= linkedinAvatarLimit {
		delete(c.dir.linkedinAvatars, oldest)
	}
	c.dir.linkedinAvatars[key] = pendingProviderAvatar{target.login, *photo, now}
}

func (c *Core) takeLinkedInAvatar(target *bridgeTarget, user networkid.UserID) *bridgev2.Avatar {
	c.dir.mu.Lock()
	defer c.dir.mu.Unlock()
	key := providerAvatarKey{target.accountID, user}
	avatar, ok := c.dir.linkedinAvatars[key]
	delete(c.dir.linkedinAvatars, key)
	if !ok || avatar.login != target.login || c.now().Sub(avatar.at) >= linkedinAvatarLifetime {
		return nil
	}
	return &avatar.photo
}

// Refresh a photo returned by the same login's recent search only after its result is chosen.
// The provider profile cooldown also covers this connector avatar download.
func (c *Core) useLinkedInAvatar(target *bridgeTarget, user networkid.UserID) {
	login := target.login
	mx, local := login.Bridge.Matrix.(*localmx.Connector)
	if !local || !login.Client.IsLoggedIn() {
		return
	}
	photo := c.takeLinkedInAvatar(target, user)
	if photo == nil {
		return
	}
	ctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
	defer cancel()
	ghost, err := login.Bridge.GetGhostByID(ctx, user)
	if err != nil || ghost == nil || !c.claimProfileRefresh(profileRefresh{target, user}, c.now()) {
		return
	}
	if mx.ApplyProfileRefresh(ctx, ghost, &bridgev2.UserInfo{Avatar: photo}) {
		c.markPeopleDirty()
	}
}
