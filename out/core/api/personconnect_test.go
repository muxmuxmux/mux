package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"

	"most/core/localmx"
	"most/core/networks"
	"most/core/people"
	"most/core/store"
)

type connectTestClient struct {
	bridgev2.NetworkAPI
	added []networkid.UserID
	state string
	err   error
	// onState runs once, after the next ConnectionState call has read the state it answers.
	onState func()
}

func (*connectTestClient) IsLoggedIn() bool { return true }
func (*connectTestClient) Disconnect()      {}
func (*connectTestClient) IsThisUser(_ context.Context, userID networkid.UserID) bool {
	return userID == "fixture-owner"
}
func (*connectTestClient) GetCapabilities(context.Context, *bridgev2.Portal) *event.RoomFeatures {
	return &event.RoomFeatures{}
}
func (c *connectTestClient) AddConnection(_ context.Context, id networkid.UserID) error {
	c.added = append(c.added, id)
	if c.err == nil {
		c.state = networks.ConnectionPending
	}
	return c.err
}
func (c *connectTestClient) ConnectionState(context.Context, networkid.UserID) (string, error) {
	state := c.state
	if hook := c.onState; hook != nil {
		c.onState = nil
		hook()
	}
	return state, nil
}

// The Connect row offers the network's add only on an account that knows the person, shows the
// state instead once connected or pending, logs every attempt, and fills Add to phone contacts
// (people.md "Connect and add").
func TestConnectRowAddsThroughTheConnector(t *testing.T) {
	for _, network := range []string{"telegram", "xmpp"} {
		t.Run(network, func(t *testing.T) { testConnectRow(t, network) })
	}
}

func testConnectRow(t *testing.T, network string) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	n, err := networks.Get(network)
	if err != nil {
		t.Skipf("%s unavailable in this test build", network)
	}
	c.mu.Lock()
	c.settings.Telegram.APIID, c.settings.Telegram.APIHash = 1, "fictional-api-hash"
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
	client := &connectTestClient{}
	if _, err = owner.NewLogin(ctx, &database.UserLogin{ID: "fixture-owner"}, &bridgev2.NewLoginParams{
		LoadUserLogin: func(_ context.Context, login *bridgev2.UserLogin) error { login.Client = client; return nil },
	}); err != nil {
		t.Fatal(err)
	}
	account := localmx.AccountID(network, "fixture-owner")
	if err = c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: network, BridgeID: network,
		LoginID: "fixture-owner", State: "CONNECTED"}); err != nil {
		t.Fatal(err)
	}
	alice, _, err := c.Store.EnsureIdentity(ctx, network, "fixture-alice", "")
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Store.AddIdentityKey(ctx, alice, "phone", "+16135550101")
	if err = c.Store.AddIdentitySource(ctx, alice, account, store.OriginSearch, "", 0); err != nil {
		t.Fatal(err)
	}
	res, _ := c.Store.DB.Exec(`INSERT INTO most_person (display_name) VALUES ('Alice Example')`)
	person, _ := res.LastInsertId()
	_, _ = c.Store.DB.Exec(`INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (?, ?, 'auto')`, person, alice)

	options := func() []ConnectOption {
		t.Helper()
		var out struct{ Options []ConnectOption }
		if err := json.Unmarshal(call(t, c, "person.connect_options", map[string]any{"person_id": person, "profile_id": store.EverythingProfile}), &out); err != nil {
			t.Fatal(err)
		}
		return out.Options
	}
	find := func(kind string) *ConnectOption {
		for _, o := range options() {
			if o.Kind == kind {
				return &o
			}
		}
		return nil
	}
	add := find(ConnectAdd)
	if add == nil || add.Network != network || add.AccountID != account || add.State != "" || add.Confirm == "" {
		t.Fatalf("add option = %+v", add)
	}
	phone := find(ConnectPhoneContact)
	if phone == nil || phone.Name != "Alice Example" || len(phone.Phones) != 1 || phone.State != "" {
		t.Fatalf("phone contact option = %+v", phone)
	}
	connect := func() string {
		return callErr(c, "person.connect", map[string]any{"person_id": person, "profile_id": store.EverythingProfile,
			"network": network, "account_id": account, "identity_id": alice})
	}
	// A second tap while the first is still reading the person's state sends nothing.
	var second string
	client.onState = func() { second = connect() }
	if got := connect(); got != "" {
		t.Fatalf("connect failed: %s", got)
	}
	if !strings.Contains(second, "another action") {
		t.Fatalf("a second tap during the first: %q", second)
	}
	if len(client.added) != 1 || client.added[0] != "fixture-alice" {
		t.Fatalf("connector calls = %v", client.added)
	}
	if network == "xmpp" {
		if add = find(ConnectAdd); add == nil || add.State != "Request sent" {
			t.Fatalf("after the request = %+v", add)
		}
		if got := connect(); !strings.Contains(got, "already") || len(client.added) != 1 {
			t.Fatalf("a second request went out: %q, %d calls", got, len(client.added))
		}
	}
	actions, err := c.Store.PersonActions(ctx, person)
	if err != nil || len(actions) != 1 || actions[0].Kind != ActionNetworkAdd || actions[0].Detail != "ok" {
		t.Fatalf("history = %+v, %v", actions, err)
	}
	// The directory listing them as a contact shows the state instead of the button.
	if err = c.Store.AddIdentitySource(ctx, alice, account, store.OriginDirectory, "contact", 1); err != nil {
		t.Fatal(err)
	}
	client.state = ""
	if add = find(ConnectAdd); add == nil || add.State == "" {
		t.Fatalf("a directory contact still offers the add: %+v", add)
	}
}

// An account whose own session is not signed in offers no add, and its add never goes out through
// another signed-in account of the network (safety.md "Person actions on a network").
func TestConnectNeverAddsThroughAnotherAccount(t *testing.T) {
	const network = "xmpp"
	c, _ := newBareCore(t)
	ctx := c.ctx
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
	// Only the other account has a session; the account that knows Alice has none.
	other := &connectTestClient{}
	if _, err = owner.NewLogin(ctx, &database.UserLogin{ID: "fixture-other"}, &bridgev2.NewLoginParams{
		LoadUserLogin: func(_ context.Context, login *bridgev2.UserLogin) error { login.Client = other; return nil },
	}); err != nil {
		t.Fatal(err)
	}
	away := localmx.AccountID(network, "fixture-away")
	for _, login := range []string{"fixture-away", "fixture-other"} {
		if err = c.Store.UpsertAccount(ctx, &store.Account{ID: localmx.AccountID(network, networkid.UserLoginID(login)), Kind: "chat",
			Network: network, BridgeID: network, LoginID: login, State: "CONNECTED"}); err != nil {
			t.Fatal(err)
		}
	}
	alice, _, err := c.Store.EnsureIdentity(ctx, network, "fixture-alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Store.AddIdentitySource(ctx, alice, away, store.OriginSearch, "", 0); err != nil {
		t.Fatal(err)
	}
	res, _ := c.Store.DB.Exec(`INSERT INTO most_person (display_name) VALUES ('Alice Example')`)
	person, _ := res.LastInsertId()
	_, _ = c.Store.DB.Exec(`INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (?, ?, 'auto')`, person, alice)

	var out struct{ Options []ConnectOption }
	if err := json.Unmarshal(call(t, c, "person.connect_options", map[string]any{"person_id": person, "profile_id": store.EverythingProfile}), &out); err != nil {
		t.Fatal(err)
	}
	for _, o := range out.Options {
		if o.Kind == ConnectAdd {
			t.Fatalf("an account with no session offers the add: %+v", o)
		}
	}
	if got := callErr(c, "person.connect", map[string]any{"person_id": person, "profile_id": store.EverythingProfile,
		"network": network, "account_id": away, "identity_id": alice}); got == "" {
		t.Fatal("the add was accepted for an account with no session")
	}
	if len(other.added) != 0 {
		t.Fatalf("another account's session carried the add: %v", other.added)
	}
	if actions, err := c.Store.PersonActions(ctx, person); err != nil || len(actions) != 0 {
		t.Fatalf("history = %+v, %v", actions, err)
	}
}

func TestOpenAppProfileLinks(t *testing.T) {
	cases := []struct {
		network, native, user, want string
	}{
		{"linkedin", "ACoAAexample", "alice-example", "https://www.linkedin.com/in/alice-example/"},
		{"linkedin", "ACoAAexample", "", ""},
		{"messenger", "100000000000001", "", "https://www.facebook.com/profile.php?id=100000000000001"},
		{"instagram", "42", "alice.example", "https://www.instagram.com/alice.example/"},
		{"instagram", "42", "bad/handle", ""},
		{"x", "123", "", "https://x.com/i/user/123"},
		{"x", "123", "alice_example", "https://x.com/alice_example"},
	}
	for _, tc := range cases {
		if got := profileLink(&people.IdentityInfo{Network: tc.network, NativeID: tc.native, Username: tc.user}); got != tc.want {
			t.Errorf("%s %q: %q, want %q", tc.network, tc.user, got, tc.want)
		}
	}
}

func TestDiscordContactChatRequiresExactPeerAndScope(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	const account = "discord:100"
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: "discord"}); err != nil {
		t.Fatal(err)
	}
	peer, _, err := c.Store.EnsureIdentity(ctx, "discord", "200", "Fixture")
	if err != nil {
		t.Fatal(err)
	}
	native := string(localmx.RoomIDFor("discord", networkid.PortalKey{ID: "300", Receiver: "100"}))
	id, _, err := c.Store.EnsureConversation(ctx, native, account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	person := &people.PersonDetail{PersonSummary: &people.PersonSummary{
		Identities: []*people.IdentityInfo{{ID: peer, Network: "discord", NativeID: "200"}},
	}, Channels: []*people.Channel{{Conversation: &store.Conversation{
		ID: id, AccountID: account, Network: "discord", Kind: "dm", NativeID: native,
	}}}}
	allowed := func(candidate string) bool { return candidate == account }
	if got := c.discordContactChat(person, allowed); got != nil {
		t.Fatalf("a portal with no verified peer produced a link: %+v", got)
	}
	if err = c.Store.AddConversationIdentity(ctx, id, peer); err != nil {
		t.Fatal(err)
	}
	if got := c.discordContactChat(person, allowed); got == nil || got.URL != "https://discord.com/channels/@me/300" || got.IdentityID != peer {
		t.Fatalf("exact Discord chat link = %+v", got)
	}
	if got := c.discordContactChat(person, func(string) bool { return false }); got != nil {
		t.Fatalf("out-of-profile chat produced a link: %+v", got)
	}
	person.Channels[0].Kind = "group"
	if got := c.discordContactChat(person, allowed); got != nil {
		t.Fatalf("group chat produced a contact link: %+v", got)
	}
}
