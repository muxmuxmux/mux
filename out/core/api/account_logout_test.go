//go:build !no_instagram

package api

import (
	"context"
	"os"
	"strings"
	"testing"

	"go.mau.fi/mautrix-meta/pkg/messagix/cookies"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
	"go.mau.fi/mautrix-meta/pkg/metaid"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/bridgev2/status"

	"most/core/localmx"
	"most/core/store"
)

func TestInstagramLogoutRetainsAccountAndHistory(t *testing.T) {
	config := Config{DataDir: t.TempDir(), LogLevel: "warn", Networks: []string{"instagram"}}
	// New points the process's TMPDIR at this test's cache directory, which is gone once the test
	// ends: without restoring it, every later test's t.TempDir fails.
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	start := func() *Core {
		t.Helper()
		c, err := New(config)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Shutdown)
		c.startWG.Wait()
		return c
	}
	c := start()
	ctx := c.ctx
	h, err := c.bridge("instagram")
	if err != nil {
		t.Fatal(err)
	}
	user, err := h.br.GetUserByMXID(ctx, localmx.OwnerMXID)
	if err != nil {
		t.Fatal(err)
	}
	const loginID = "112"
	const providerID = "9912"
	const fixture = "fixture-reusable-cookie"
	const accountID = "instagram:" + loginID
	newLogin := func(loginID networkid.UserLoginID, identity string, auth *cookies.Cookies) *bridgev2.UserLogin {
		t.Helper()
		login, err := user.NewLogin(ctx, &database.UserLogin{ID: loginID, RemoteName: "Example", Metadata: &metaid.UserLoginMetadata{
			Platform: types.Instagram, IGID: identity, Cookies: auth, BackfillCompleted: true,
		}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		c.upsertLoginAccount("instagram", login.ID, login.RemoteName)
		return login
	}
	auth := &cookies.Cookies{Platform: types.Instagram}
	auth.UpdateValues(map[cookies.MetaCookieName]string{cookies.IGCookieDSUserID: providerID, cookies.IGCookieSessionID: fixture})
	login := newLogin(loginID, providerID, auth)
	other := newLogin("116", "9916", nil)
	if _, err = c.Store.SetAccountState(ctx, accountID, "BAD_CREDENTIALS", "fixture", "", ""); err != nil {
		t.Fatal(err)
	}
	for _, id := range []networkid.UserLoginID{login.ID, other.ID} {
		if _, err = c.Store.DB.ExecContext(ctx, `INSERT INTO meta_reconnection_state (bridge_id, login_id, state) VALUES ('instagram', ?, ?)`, id, `{"fixture":"`+fixture+`"}`); err != nil {
			t.Fatal(err)
		}
		if _, err = c.Store.DB.ExecContext(ctx, `INSERT INTO meta_instagram_seq_id (bridge_id, login_id, seq_id, timestamp) VALUES ('instagram', ?, 42, 10)`, id); err != nil {
			t.Fatal(err)
		}
	}
	conv, _, err := c.Store.EnsureConversation(ctx, "fixture-room", accountID, "dm")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Store.InsertItem(ctx, &store.Item{AccountID: accountID, ConversationID: conv, Kind: "message", NativeID: "fixture-message", TS: 123, Summary: "Saved history"}, true); err != nil {
		t.Fatal(err)
	}
	muted := true
	if _, err = c.setAccountPrefs(accountID, nil, &muted, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	acc, _ := c.Store.GetAccount(ctx, accountID)
	if v := c.accountView(ctx, acc); v.CanLogout || v.LoggedOutLocally {
		t.Fatal("a rejected status with a surviving primary session offered logout")
	}
	if err = c.logoutAccount(accountID); err != errInstagramLogoutActive {
		t.Fatalf("logout with primary credentials = %v", err)
	}
	meta := login.Metadata.(*metaid.UserLoginMetadata)
	meta.Cookies = nil
	meta.InstagramNativeSession = &types.InstagramNativeSession{UserID: providerID, Authorization: fixture}
	if err := login.Save(ctx); err != nil {
		t.Fatal(err)
	}
	if v := c.accountView(ctx, acc); !v.CanLogout || v.LoggedOutLocally {
		t.Fatal("a stopped provider session did not offer logout")
	}
	call(t, c, "account.logout", map[string]string{"account_id": accountID})
	if login.Client.IsLoggedIn() || meta.Cookies != nil || meta.InstagramNativeSession != nil {
		t.Fatal("logged-out client still holds its sign-in")
	}
	for table, want := range map[string]int{"meta_reconnection_state": 1, "meta_instagram_seq_id": 1} {
		var retained int
		if err = c.Store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+` WHERE bridge_id = 'instagram' AND login_id = '116'`).Scan(&retained); err != nil || retained != want {
			t.Fatalf("other login's %s count = %d, %v", table, retained, err)
		}
		var removed int
		if err = c.Store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+` WHERE bridge_id = 'instagram' AND login_id = ?`, loginID).Scan(&removed); err != nil || removed != 0 {
			t.Fatalf("retained login's %s count = %d, %v", table, removed, err)
		}
	}
	var raw string
	if err = c.Store.DB.QueryRowContext(ctx, `SELECT metadata FROM user_login WHERE bridge_id = 'instagram' AND id = ?`, loginID).Scan(&raw); err != nil || strings.Contains(raw, fixture) {
		t.Fatalf("active connector credential was retained or could not be checked: %v", err)
	}
	(*sink)(c).BridgeState(ctx, "instagram", &status.BridgeState{RemoteID: loginID, StateEvent: status.StateConnected})
	assertLoggedOut := func(c *Core) {
		t.Helper()
		acc, err := c.Store.GetAccount(c.ctx, accountID)
		if err != nil || acc == nil {
			t.Fatalf("account was removed: %v", err)
		}
		v := c.accountView(c.ctx, acc)
		if !v.LoggedOutLocally || v.CanReconnect || v.CanLogout || v.Attention != nil || !v.Prefs.Muted {
			t.Fatalf("retained view = %+v", v)
		}
		if err := c.reconnectAccount(accountID); err != errAccountLoggedOut {
			t.Fatalf("reconnect got %v, want explicit sign-in", err)
		}
		var saved int
		if err := c.Store.DB.QueryRowContext(c.ctx, `SELECT COUNT(*) FROM most_item WHERE conversation_id = ? AND native_id = 'fixture-message'`, conv).Scan(&saved); err != nil || saved != 1 {
			t.Fatalf("saved messages = %d, %v", saved, err)
		}
	}
	assertLoggedOut(c)
	c.Shutdown()
	c = start()
	assertLoggedOut(c)
	h, err = c.bridge("instagram")
	if err != nil {
		t.Fatal(err)
	}
	user, err = h.br.GetUserByMXID(c.ctx, localmx.OwnerMXID)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate the metadata returned by the provider before the browser flow may persist or start it.
	authenticatedLogin := func(identity string) (*bridgev2.UserLogin, error) {
		return user.NewLogin(c.ctx, &database.UserLogin{ID: loginID, Metadata: &metaid.UserLoginMetadata{
			Platform: types.Instagram, IGID: identity, Cookies: auth,
		}}, nil)
	}
	if _, err = authenticatedLogin("2218"); err == nil {
		t.Fatal("a different provider identity restored the retained bridge login")
	}
	assertLoggedOut(c)
	if err = c.Store.DB.QueryRowContext(c.ctx, `SELECT metadata FROM user_login WHERE bridge_id = 'instagram' AND id = ?`, loginID).Scan(&raw); err != nil || strings.Contains(raw, fixture) {
		t.Fatalf("a refused identity stored auth before client load: %v", err)
	}
	login, err = authenticatedLogin(providerID)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.finishInstagramRelogin(login, accountID); err != nil {
		t.Fatal(err)
	}
	acc, _ = c.Store.GetAccount(c.ctx, accountID)
	if acc == nil || acc.LoggedOutLocally() {
		t.Fatal("the exact login did not reactivate the retained account")
	}
}

// Check that account logout can cancel one Instagram request without affecting another sign-in.
func TestInstagramLogoutCancelsOnlySelectedStoryRequest(t *testing.T) {
	var requests instagramStoryRequests
	one, _ := requests.start(context.Background(), "instagram:1", "tray")
	two, _ := requests.start(context.Background(), "instagram:2", "tray")
	requests.cancelAccount("instagram:1")
	if one.run.Err() != context.Canceled || two.run.Err() != nil {
		t.Fatal("cancellation was not scoped to the exact account")
	}
	requests.finish("instagram:1", one, context.Canceled)
	requests.finish("instagram:2", two, nil)
}
