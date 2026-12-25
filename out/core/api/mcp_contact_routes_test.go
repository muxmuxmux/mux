package api

import (
	"context"
	"encoding/json"
	"testing"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/localmx"
	"most/core/networks"
	"most/core/store"
	tb "most/core/toolbroker"
)

func TestMCPContactDefaultRoutes(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	const network = "whatsapp"
	n, err := networks.Get(network)
	if err != nil {
		t.Skipf("%s unavailable in this test build", network)
	}
	c.mu.Lock()
	c.bridges[network] = &bridgeHandle{net: n}
	c.mu.Unlock()
	if err := c.startBridge(network); err != nil {
		t.Fatal(err)
	}
	h, err := c.bridge(network)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := h.br.GetUserByMXID(ctx, localmx.OwnerMXID)
	if err != nil {
		t.Fatal(err)
	}
	defaultLogin, otherLogin := networkid.UserLoginID("fixture-first"), networkid.UserLoginID("fixture-second")
	for _, loginID := range []networkid.UserLoginID{defaultLogin, otherLogin} {
		_, err := owner.NewLogin(ctx, &database.UserLogin{ID: loginID}, &bridgev2.NewLoginParams{
			LoadUserLogin: func(_ context.Context, login *bridgev2.UserLogin) error {
				login.Client = &blockingTestClient{}
				return nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Store.UpsertAccount(ctx, &store.Account{ID: localmx.AccountID(network, loginID), Kind: "chat", Network: network,
			BridgeID: network, LoginID: string(loginID), State: "CONNECTED"}); err != nil {
			t.Fatal(err)
		}
	}

	const peer = "16135550122"
	personID := broadcastPerson(t, c, "Rupert Fixture", peer, false)
	identities, err := c.Store.PersonIdentities(ctx, personID)
	if err != nil || len(identities) != 1 {
		t.Fatalf("synthetic contact identities: %v", err)
	}
	makeChat := func(loginID networkid.UserLoginID, portalID networkid.PortalID) int64 {
		t.Helper()
		key := networkid.PortalKey{ID: portalID, Receiver: loginID}
		room := localmx.RoomIDFor(network, key)
		if err := h.br.DB.Portal.Insert(ctx, &database.Portal{BridgeID: h.br.ID, PortalKey: key, MXID: room,
			OtherUserID: peer, RoomType: database.RoomTypeDM}); err != nil {
			t.Fatal(err)
		}
		chat, _, err := c.Store.EnsureConversation(ctx, room.String(), localmx.AccountID(network, loginID), "dm")
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Store.AddConversationIdentity(ctx, chat, identities[0].ID); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Store.DB.ExecContext(ctx, `UPDATE most_conversation SET thread_kind = 'person', thread_person_id = ?, title = 'Rupert Fixture' WHERE id = ?`, personID, chat); err != nil {
			t.Fatal(err)
		}
		return chat
	}
	defaultChat, otherChat := makeChat(defaultLogin, peer), makeChat(otherLogin, peer)
	defaultAccount, otherAccount := localmx.AccountID(network, defaultLogin), localmx.AccountID(network, otherLogin)
	setDefault := func(chat int64, account string) {
		t.Helper()
		if err := c.Store.SetPersonDefaultChannel(ctx, personID, &store.DefaultChannel{ConversationID: chat, AccountID: account, Peer: peer}); err != nil {
			t.Fatal(err)
		}
	}
	setDefault(defaultChat, defaultAccount)

	f := &mcpFixture{c: c, s: c.Store}
	sent := f.fakeSend()
	scopes := []tb.Scope{tb.ScopePeople, tb.ScopeAccounts, tb.ScopeChats, tb.ScopeChatSend}
	grant := func(accounts ...string) tb.Principal {
		t.Helper()
		return f.open(t, tb.Grant{Profiles: []string{store.GlobalProfile}, Accounts: accounts, Scopes: scopes})
	}
	p := grant(defaultAccount, otherAccount)
	personResult := func(p tb.Principal, tool string, extras map[string]any, dest any) {
		t.Helper()
		args := map[string]any{"profile_id": store.GlobalProfile}
		for key, value := range extras {
			args[key] = value
		}
		r := f.call(t, p, tool, args)
		if r.Error != nil {
			t.Fatalf("%s: %v", tool, r.Error)
		}
		if err := json.Unmarshal(r.Data, dest); err != nil {
			t.Fatalf("%s response: %v", tool, err)
		}
	}
	assertDefault := func(got mcpDefaultChat) {
		t.Helper()
		if got.Status != "available" || got.Route == nil || !got.Route.IsDefault ||
			got.Route.RouteRef != "chat:"+idStr(defaultChat) || got.Route.AccountID != defaultAccount {
			t.Fatalf("wrong default route: %+v", got)
		}
	}
	var personData struct {
		DefaultChat mcpDefaultChat   `json:"default_chat"`
		Routes      []mcpPersonRoute `json:"routes"`
	}
	for _, tool := range []string{"mux.get_person", "mux.list_routes"} {
		personResult(p, tool, map[string]any{"person_id": idStr(personID)}, &personData)
		assertDefault(personData.DefaultChat)
	}
	if len(personData.Routes) != 2 {
		t.Fatalf("wrong granted routes: %+v", personData.Routes)
	}
	for _, route := range personData.Routes {
		if route.IsDefault != (route.ChatID == idStr(defaultChat)) {
			t.Fatalf("wrong route marker: %+v", route)
		}
	}
	var contacts struct {
		People []mcpPersonHit `json:"people"`
	}
	personResult(p, "mux.search_contacts", map[string]any{"query": "Rupert"}, &contacts)
	if len(contacts.People) != 1 || contacts.People[0].PersonID != idStr(personID) {
		t.Fatalf("unexpected contact hits: %+v", contacts.People)
	}
	assertDefault(contacts.People[0].DefaultChat)
	var chatData struct {
		Chats []mcpChat `json:"chats"`
		Chat  mcpChat   `json:"chat"`
	}
	personResult(p, "mux.search_chats", map[string]any{"kind": "dm"}, &chatData)
	if len(chatData.Chats) != 2 {
		t.Fatalf("wrong chat results: %+v", chatData.Chats)
	}
	for _, chat := range chatData.Chats {
		if chat.IsDefault != (chat.ChatID == idStr(defaultChat)) {
			t.Fatalf("wrong chat marker: %+v", chat)
		}
	}
	personResult(p, "mux.get_chat", map[string]any{"chat_id": idStr(defaultChat)}, &chatData)
	if !chatData.Chat.IsDefault {
		t.Fatalf("default chat detail missing its marker: %+v", chatData.Chat)
	}
	var filtered struct {
		DefaultChat mcpDefaultChat `json:"default_chat"`
	}
	personResult(p, "mux.list_routes", map[string]any{"person_id": idStr(personID), "account_id": otherAccount}, &filtered)
	if filtered.DefaultChat.Status != "unavailable" || filtered.DefaultChat.Route != nil {
		t.Fatalf("filtered-out route was returned: %+v", filtered)
	}

	propose := func(p tb.Principal, extras map[string]any) *tb.Result {
		t.Helper()
		args := map[string]any{"profile_id": store.GlobalProfile, "person_id": idStr(personID), "body": "Fictional reply"}
		for key, value := range extras {
			args[key] = value
		}
		return f.call(t, p, "mux.send_message", args)
	}
	implicit := propose(p, map[string]any{"request_id": "default-request"})
	override := propose(p, map[string]any{"account_id": otherAccount})
	if implicit.Error != nil || implicit.Proposal == nil || override.Error != nil || override.Proposal == nil || sent.calls != 0 {
		t.Fatalf("expected review before sending: %v / %v, calls %d", implicit.Error, override.Error, sent.calls)
	}
	if retry := propose(p, map[string]any{"request_id": "default-request"}); retry.Proposal == nil || retry.Proposal.ID != implicit.Proposal.ID {
		t.Fatal("retry did not reuse the reviewed operation")
	}
	approve := func(result *tb.Result) string {
		t.Helper()
		ref, err := c.broker.Approve(result.Proposal.ID)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	if out := c.broker.ExecuteApproved(ctx, approve(override)); out.Error != nil || sent.conv != otherChat || sent.calls != 1 {
		t.Fatalf("account override sent on the wrong route: %v, %+v", out.Error, sent)
	}
	if conflicting := propose(p, map[string]any{"route_ref": "chat:" + idStr(defaultChat)}); conflicting.Error == nil || conflicting.Error.Class != tb.ErrInvalidArgument {
		t.Fatal("combined person and route reference was accepted")
	}
	ref := approve(implicit)
	setDefault(otherChat, otherAccount)
	if out := c.broker.ExecuteApproved(ctx, ref); out.Error == nil || out.Error.Class != tb.ErrStaleReview || sent.calls != 1 {
		t.Fatalf("default changed after approval: %v, sends %d", out.Error, sent.calls)
	}
	setDefault(defaultChat, defaultAccount)
	if r := propose(p, nil); r.Error != nil || r.Proposal == nil {
		t.Fatalf("default route proposal: %v", r.Error)
	} else if out := c.broker.ExecuteApproved(ctx, approve(r)); out.Error != nil || sent.conv != defaultChat || sent.calls != 2 {
		t.Fatalf("default send used the wrong route: %v, %+v", out.Error, sent)
	}
	narrow := grant(otherAccount)
	personResult(narrow, "mux.get_person", map[string]any{"person_id": idStr(personID)}, &filtered)
	if filtered.DefaultChat.Status != "unavailable" || filtered.DefaultChat.Route != nil {
		t.Fatalf("hidden route was returned: %+v", filtered)
	}
	if blocked := propose(narrow, nil); blocked.Error == nil || blocked.Error.Class != tb.ErrUnsupported || sent.calls != 2 {
		t.Fatal("implicit send substituted the only granted route for the default")
	}
	makeChat(otherLogin, "second-fixture-portal")
	if ambiguous := propose(p, map[string]any{"account_id": otherAccount}); ambiguous.Error == nil || ambiguous.Error.Class != tb.ErrInvalidArgument || sent.calls != 2 {
		t.Fatal("account with multiple eligible chats was not disambiguated")
	}
}
