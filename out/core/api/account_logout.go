package api

import (
	"encoding/json"
	"errors"
	"strconv"

	"go.mau.fi/mautrix-meta/pkg/messagix/cookies"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
	"go.mau.fi/mautrix-meta/pkg/metaid"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/status"

	"most/core/localmx"
	"most/core/networks"
	"most/core/store"
)

var errAccountLoggedOut = errors.New("log in to this account again")
var errInstagramLogoutActive = errors.New("Instagram still has a sign-in or a connection on this device")

func supportsAccountLogout(acc *store.Account) bool {
	if acc == nil || acc.Kind != "chat" || acc.Network != "instagram" || acc.BridgeID != "instagram" || acc.LoginID == "" {
		return false
	}
	_, err := networks.Get(acc.Network)
	return err == nil
}

func instagramLoginIdentity(meta *metaid.UserLoginMetadata) string {
	if meta == nil || meta.Platform != types.Instagram {
		return ""
	}
	identity := meta.IGID
	if identity == "" && meta.Cookies != nil {
		identity = meta.Cookies.Get(cookies.IGCookieDSUserID)
	}
	id, err := strconv.ParseUint(identity, 10, 64)
	if err != nil || id == 0 || strconv.FormatUint(id, 10) != identity {
		return ""
	}
	return identity
}

func withoutInstagramCredentials(meta *metaid.UserLoginMetadata) *metaid.UserLoginMetadata {
	return &metaid.UserLoginMetadata{
		Platform: meta.Platform, IGID: instagramLoginIdentity(meta),
		BackfillCompleted: meta.BackfillCompleted, E2EEBackfillCompleted: meta.E2EEBackfillCompleted,
		ThreadBackfillCursor: meta.ThreadBackfillCursor,
	}
}

func (c *Core) logoutAccount(id string) error {
	c.instagramSessionMu.Lock()
	defer c.instagramSessionMu.Unlock()
	acc, err := c.Store.GetAccount(c.ctx, id)
	if err != nil {
		return err
	}
	if !supportsAccountLogout(acc) {
		return errors.New("this account does not support keeping its chats after logout")
	}
	if acc.LoggedOutLocally() {
		return nil
	}
	login, meta, err := c.stoppedInstagramLogin(acc)
	if err != nil {
		return err
	}
	return c.retainInstagramLogout(acc.ID, login, meta, instagramLoginIdentity(meta))
}

func (c *Core) stoppedInstagramLogin(acc *store.Account) (*bridgev2.UserLogin, *metaid.UserLoginMetadata, error) {
	login, err := c.cachedBridgeLogin(acc)
	if err != nil {
		return nil, nil, err
	}
	meta, ok := login.Metadata.(*metaid.UserLoginMetadata)
	if !ok || login.UserMXID != localmx.OwnerMXID || instagramLoginIdentity(meta) == "" {
		return nil, nil, errors.New("the Instagram sign-in could not be verified")
	}
	connector, ok := login.Bridge.Network.(interface {
		CanForgetStoppedLogin(*bridgev2.UserLogin) bool
	})
	if !ok || !connector.CanForgetStoppedLogin(login) {
		return nil, nil, errInstagramLogoutActive
	}
	return login, meta, nil
}

func (c *Core) retainInstagramLogout(id string, login *bridgev2.UserLogin, meta *metaid.UserLoginMetadata, identity string) error {
	cleared := withoutInstagramCredentials(meta)
	cleared.IGID = identity
	raw, err := json.Marshal(cleared)
	if err != nil {
		return err
	}
	if err = c.Store.LogOutInstagram(c.ctx, id, string(login.ID), identity, raw); err != nil {
		return err
	}
	c.keeper.onState(id, string(status.StateLoggedOut))
	c.instagramStories.cancelAccount(id)
	c.noteConnected(id, false)
	// Preserve the connector's pointer to its own metadata. The transport is already stopped.
	*meta = *cleared
	c.publishAccount(id)
	return nil
}

func (c *Core) finishInstagramRelogin(login *bridgev2.UserLogin, accountID string) error {
	if login == nil {
		return nil
	}
	acc, err := c.Store.GetAccount(c.ctx, accountID)
	if err != nil || acc == nil || !acc.LoggedOutLocally() {
		return err
	}
	meta, ok := login.Metadata.(*metaid.UserLoginMetadata)
	if !ok || meta.Cookies == nil || instagramLoginIdentity(meta) == "" || acc.LoginID != string(login.ID) {
		return errors.New("the Instagram sign-in could not be verified")
	}
	state := login.BridgeState.GetPrev().StateEvent
	if state == "" || state == status.StateLoggedOut || state == status.StateBadCredentials {
		state = status.StateConnecting
	}
	restored, err := c.Store.RestoreInstagramLogin(c.ctx, acc.ID, acc.LoginID, instagramLoginIdentity(meta), string(state))
	if err != nil {
		return err
	}
	if !restored {
		return errors.New("Instagram returned a different account for this sign-in")
	}
	c.keeper.onState(acc.ID, string(state))
	c.noteConnected(acc.ID, state == status.StateConnected)
	c.publishAccount(acc.ID)
	return nil
}
