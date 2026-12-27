//go:build !no_linkedin

package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"

	"most/core/localmx"
	"most/core/networks"
	"most/core/store"
)

type linkedInProvisionTrap struct {
	calls *atomic.Int32
}

func (*linkedInProvisionTrap) Connect(context.Context)                           {}
func (*linkedInProvisionTrap) Disconnect()                                       {}
func (*linkedInProvisionTrap) IsLoggedIn() bool                                  { return true }
func (*linkedInProvisionTrap) LogoutRemote(context.Context)                      {}
func (*linkedInProvisionTrap) IsThisUser(context.Context, networkid.UserID) bool { return false }

func (*linkedInProvisionTrap) GetChatInfo(context.Context, *bridgev2.Portal) (*bridgev2.ChatInfo, error) {
	return &bridgev2.ChatInfo{}, nil
}

func (*linkedInProvisionTrap) GetUserInfo(context.Context, *bridgev2.Ghost) (*bridgev2.UserInfo, error) {
	return &bridgev2.UserInfo{}, nil
}

func (*linkedInProvisionTrap) GetCapabilities(context.Context, *bridgev2.Portal) *event.RoomFeatures {
	return &event.RoomFeatures{}
}

func (l *linkedInProvisionTrap) HandleMatrixMessage(context.Context, *bridgev2.MatrixMessage) (*bridgev2.MatrixMessageResponse, error) {
	l.calls.Add(1)
	return nil, errors.New("unexpected provider message")
}

func (l *linkedInProvisionTrap) ResolveIdentifier(context.Context, string, bool) (*bridgev2.ResolveIdentifierResponse, error) {
	l.calls.Add(1)
	return nil, errors.New("unexpected provider identifier resolution")
}

func (l *linkedInProvisionTrap) CreateChatWithGhost(context.Context, *bridgev2.Ghost) (*bridgev2.CreateChatResponse, error) {
	l.calls.Add(1)
	return nil, errors.New("unexpected provider DM creation")
}

func (l *linkedInProvisionTrap) CreateGroup(context.Context, *bridgev2.GroupCreateParams) (*bridgev2.CreateChatResponse, error) {
	l.calls.Add(1)
	return nil, errors.New("unexpected provider group creation")
}

func TestLinkedInNewChatNeverInvokesProviderProvisioning(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	network, err := networks.Get("linkedin")
	if err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.bridges["linkedin"] = &bridgeHandle{net: network}
	c.mu.Unlock()
	if err = c.startBridge("linkedin"); err != nil {
		t.Fatal(err)
	}
	h, err := c.bridge("linkedin")
	if err != nil {
		t.Fatal(err)
	}
	owner, err := h.br.GetUserByMXID(ctx, localmx.OwnerMXID)
	if err != nil {
		t.Fatal(err)
	}
	var dispatched atomic.Int32
	addAccount := func(loginID networkid.UserLoginID) string {
		t.Helper()
		_, err := owner.NewLogin(ctx, &database.UserLogin{ID: loginID}, &bridgev2.NewLoginParams{
			LoadUserLogin: func(_ context.Context, login *bridgev2.UserLogin) error {
				login.Client = &linkedInProvisionTrap{calls: &dispatched}
				return nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		account := localmx.AccountID("linkedin", loginID)
		if err = c.Store.UpsertAccount(ctx, &store.Account{
			ID: account, Kind: "chat", Network: "linkedin", BridgeID: h.mx.BridgeID, LoginID: string(loginID),
		}); err != nil {
			t.Fatal(err)
		}
		return account
	}
	loginID := networkid.UserLoginID("fixture-owner")
	account := addAccount(loginID)
	otherAccount := addAccount("fixture-other")
	peer := networkid.UserID("ACoAA" + strings.Repeat("a", 34))
	identityID, _, err := c.Store.EnsureIdentity(ctx, "linkedin", string(peer), "")
	if err != nil {
		t.Fatal(err)
	}
	wantReason := "Start new LinkedIn chats and groups in LinkedIn"
	caps := c.chatCaps("linkedin")
	if caps.StartChat || caps.CreateGroup || caps.StartReason != wantReason || caps.GroupReason != wantReason || len(caps.Accounts) != 2 {
		t.Errorf("unexpected LinkedIn provisioning capabilities: %+v", caps)
	}
	for _, acct := range caps.Accounts {
		if acct.StartChat || acct.CreateGroup {
			t.Errorf("account advertised unsafe creation: %+v", acct)
		}
	}
	start := map[string]any{"identity_id": identityID, "account_id": account}
	if got := callErr(c, "chat.start", start); got != wantReason {
		t.Errorf("missing DM returned %q", got)
	}
	if got := callErr(c, "chat.create_group", map[string]any{
		"network": "linkedin", "account_id": account, "name": "Fixture group", "identity_ids": []int64{identityID},
	}); got != wantReason {
		t.Errorf("new group returned %q", got)
	}

	portalKey := networkid.PortalKey{ID: "fixture-existing-dm", Receiver: loginID}
	room := localmx.RoomIDFor("linkedin", portalKey)
	if err = h.br.DB.Portal.Insert(ctx, &database.Portal{
		PortalKey: portalKey, MXID: room, OtherUserID: peer, RoomType: database.RoomTypeDM,
	}); err != nil {
		t.Fatal(err)
	}
	existing, err := c.conversationForRoom(string(room), account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	var opened store.Conversation
	if err = json.Unmarshal(call(t, c, "chat.start", start), &opened); err != nil {
		t.Fatal(err)
	}
	if opened.ID != existing.ID || opened.AccountID != account || opened.NativeID != string(room) {
		t.Errorf("existing DM opened the wrong route: %+v", opened)
	}
	if got := callErr(c, "chat.start", map[string]any{"identity_id": identityID, "account_id": otherAccount}); got != wantReason {
		t.Errorf("different account reused the existing DM or provisioned another: %q", got)
	}

	groupRoom := localmx.RoomIDFor("linkedin", networkid.PortalKey{ID: "fixture-existing-group", Receiver: loginID})
	group, err := c.conversationForRoom(string(groupRoom), account, "group")
	if err != nil {
		t.Fatal(err)
	}
	var target directChatTarget
	if err = json.Unmarshal(call(t, c, "chat.direct_open", map[string]any{"conversation_id": group.ID}), &target); err != nil {
		t.Fatal(err)
	}
	if target.ConversationID != group.ID {
		t.Errorf("existing group did not open: %+v", target)
	}
	for _, id := range []int64{existing.ID, group.ID} {
		if items, err := c.Store.ListItems(ctx, id, 0, 10); err != nil || len(items) != 0 {
			t.Errorf("opening the chat produced messages: count=%d err=%v", len(items), err)
		}
	}
	if got := dispatched.Load(); got != 0 {
		t.Errorf("opened or refused chat with %d provider provisioning or send calls", got)
	}
}
