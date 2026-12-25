//go:build goolm

package matrix

import (
	"context"
	"testing"

	"github.com/rs/zerolog"
	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// Start chat creates one encrypted direct room that invites the person and joins m.direct, and a
// second Start chat reuses it (people.md "Connect and add").
func TestStartChatCreatesOneDirectRoom(t *testing.T) {
	ctx := context.Background()
	env := startEnv(t)
	f := env.fake
	me := "@me:" + fakeServer
	token := f.addToken(me, "MUX", password)
	cli, err := mautrix.NewClient(f.srv.URL, id.UserID(me), token)
	if err != nil {
		t.Fatal(err)
	}
	cli.Log = zerolog.Nop()
	cli.DeviceID = "MUX"
	bob := id.UserID("@bob:" + fakeServer)
	if err = cli.SetAccountData(ctx, event.AccountDataDirectChats.Type,
		&event.DirectChatsEventContent{bob: {"!old:" + fakeServer}}); err != nil {
		t.Fatal(err)
	}
	login := &bridgev2.UserLogin{UserLogin: &database.UserLogin{ID: "me", Metadata: &UserLoginMetadata{UserID: id.UserID(me)}}}
	c := &MatrixClient{mc: env.mc, cli: cli, login: login, log: zerolog.Nop()}
	defer c.stopCrypto()
	alice := id.UserID("@alice:" + fakeServer)

	resolved, err := c.ResolveIdentifier(ctx, string(alice), false)
	if err != nil || resolved.Chat != nil || resolved.UserID != GhostID(alice) {
		t.Fatalf("resolve without a chat = %+v, %v", resolved, err)
	}
	if len(f.created) != 0 {
		t.Fatal("resolving alone created a room")
	}
	first, err := c.ResolveIdentifier(ctx, string(alice), true)
	if err != nil || first.Chat == nil {
		t.Fatalf("start chat = %+v, %v", first, err)
	}
	if len(f.created) != 1 {
		t.Fatalf("rooms created = %d", len(f.created))
	}
	if !c.RoomUsesMessageEncryption(ctx, id.RoomID(first.Chat.PortalKey.ID)) {
		t.Fatal("the new direct chat's encrypted mode was not cached for its first send")
	}
	body := f.created[0]
	invite, _ := body["invite"].([]any)
	if body["is_direct"] != true || len(invite) != 1 || invite[0] != string(alice) || body["preset"] != "trusted_private_chat" {
		t.Fatalf("createRoom body = %v", body)
	}
	var direct event.DirectChatsEventContent
	if err = cli.GetAccountData(ctx, event.AccountDataDirectChats.Type, &direct); err != nil {
		t.Fatal(err)
	}
	if len(direct[alice]) != 1 || len(direct[bob]) != 1 {
		t.Fatalf("m.direct = %v", direct)
	}
	again, err := c.ResolveIdentifier(ctx, string(alice), true)
	if err != nil || again.Chat == nil || again.Chat.PortalKey != first.Chat.PortalKey || len(f.created) != 1 {
		t.Fatalf("second start chat = %+v, %v (created %d)", again, err, len(f.created))
	}
	// A direct chat the account has left is passed over: for another one it is still in, or a new one.
	bobRoom, left := "!bob:"+fakeServer, "!abandoned:"+fakeServer
	f.addRoom(bobRoom, []string{me, string(bob)})
	f.addRoom(left, []string{string(bob)})
	c.meta().Direct[id.RoomID(left)], c.meta().Direct[id.RoomID(bobRoom)] = bob, bob
	if kept, err := c.ResolveIdentifier(ctx, string(bob), true); err != nil || kept.Chat == nil || string(kept.Chat.PortalKey.ID) != bobRoom || len(f.created) != 1 {
		t.Fatalf("start chat with a left room = %+v, %v (created %d)", kept, err, len(f.created))
	}
	delete(c.meta().Direct, id.RoomID(bobRoom))
	if fresh, err := c.ResolveIdentifier(ctx, string(bob), true); err != nil || fresh.Chat == nil || string(fresh.Chat.PortalKey.ID) == left || len(f.created) != 2 {
		t.Fatalf("start chat with only a left room = %+v, %v (created %d)", fresh, err, len(f.created))
	}
	if _, err = c.ResolveIdentifier(ctx, me, true); err == nil {
		t.Fatal("started a chat with myself")
	}
	if _, err = c.ResolveIdentifier(ctx, "not-a-user", true); err == nil {
		t.Fatal("accepted a non-Matrix ID")
	}
	c.stopCrypto()
	if c.RoomUsesMessageEncryption(ctx, id.RoomID(first.Chat.PortalKey.ID)) {
		t.Fatal("the disconnected Matrix account still confirmed chat encryption")
	}
}
