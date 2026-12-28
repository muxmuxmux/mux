//go:build !no_whatsapp

package api

import (
	"encoding/json"
	"testing"
	"time"

	"go.mau.fi/mautrix-whatsapp/pkg/waid"
	"go.mau.fi/whatsmeow/types"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/id"

	"most/core/localmx"
	"most/core/networks"
	"most/core/people"
	"most/core/store"
)

func TestWhatsAppLiveProjection(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	net, err := networks.Get("whatsapp")
	if err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.bridges["whatsapp"] = &bridgeHandle{net: net}
	c.mu.Unlock()
	if err = c.startBridge("whatsapp"); err != nil {
		t.Fatal(err)
	}
	h, err := c.bridge("whatsapp")
	if err != nil {
		t.Fatal(err)
	}
	const first, second = networkid.UserLoginID("16135550100"), networkid.UserLoginID("16135550102")
	for _, login := range []networkid.UserLoginID{first, second} {
		if err := c.Store.UpsertAccount(ctx, &store.Account{ID: localmx.AccountID("whatsapp", login), Kind: "chat", Network: "whatsapp"}); err != nil {
			t.Fatal(err)
		}
	}
	login := &bridgev2.UserLogin{UserLogin: &database.UserLogin{ID: first}, Bridge: h.br}
	phone := types.NewJID("16135550101", types.DefaultUserServer)
	lid := types.NewJID("90001", types.HiddenUserServer)
	ghosts := []networkid.UserID{waid.MakeUserID(phone), waid.MakeUserID(lid)}
	now := time.Now().Truncate(time.Second)
	group := types.NewJID("12345", types.GroupServer)
	broadcast := types.NewJID("location", types.BroadcastServer)
	const live = `{"msgtype":"m.location","body":"Live location: 48.1, 17.1\n\nLive updates are only visible in the WhatsApp app.","geo_uri":"geo:48.1,17.1"}`
	const notice = `{"msgtype":"m.notice","body":"Started sharing live location: Heading out\n\nUse the WhatsApp app to see the location."}`
	const static = `{"msgtype":"m.location","body":"Location: Park","geo_uri":"geo:48.1,17.1"}`
	insert := func(t *testing.T, native string, receiver networkid.UserLoginID, route, sender types.JID, ts time.Time, payload string) (int64, int64) {
		t.Helper()
		account := localmx.AccountID("whatsapp", receiver)
		portal := networkid.PortalKey{ID: waid.MakePortalID(route), Receiver: receiver}
		if route.IsBroadcastList() {
			portal.ID = waid.MakePortalID(sender)
		}
		if _, err := h.br.GetPortalByKey(ctx, portal); err != nil {
			t.Fatal(err)
		}
		conv, _, err := c.Store.EnsureConversation(ctx, string(localmx.RoomIDFor("whatsapp", portal)), account, "dm")
		if err != nil {
			t.Fatal(err)
		}
		userID := waid.MakeUserID(sender)
		ghost, err := h.br.GetGhostByID(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		identity, _, err := c.Store.EnsureIdentity(ctx, "whatsapp", string(userID), ghost.Intent.GetMXID().String())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := people.Resolve(ctx, c.Store, identity); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Store.InsertItem(ctx, &store.Item{AccountID: account, ConversationID: conv, Kind: "message", NativeID: native,
			SenderIdentityID: &identity, TS: ts.UnixMilli(), Payload: json.RawMessage(payload)}, false); err != nil {
			t.Fatal(err)
		}
		if err := h.br.DB.Message.Insert(ctx, &database.Message{ID: waid.MakeMessageID(route, sender, native), MXID: id.EventID(native),
			Room: portal, SenderID: userID, SenderMXID: ghost.Intent.GetMXID(), Timestamp: ts}); err != nil {
			t.Fatal(err)
		}
		return conv, identity
	}
	start := now.Add(-time.Minute)
	insert(t, "$one-time", first, phone, phone, start, static)
	insert(t, "$legacy-broadcast", first, broadcast, phone, start, live)
	insert(t, "$second-account", second, group, phone, start, live)
	update := networks.LiveEvent{Network: "whatsapp", Login: login, SenderIDs: ghosts, Lat: 48.2, Lng: 17.2, Updated: now}
	if c.applyLiveEvent(update) {
		t.Fatal("an update with no native share should wait for the start")
	}
	t.Run("lone notice stays a notice", func(t *testing.T) {
		const noticeID = "$notice-alone"
		insert(t, noticeID, first, group, lid, start, notice)
		t.Cleanup(func() {
			if err := c.Store.DeleteItemForMe(ctx, noticeID); err != nil {
				t.Fatal(err)
			}
		})
		if !c.applyLiveEvent(update) {
			t.Fatal("a lone native notice was not recognized")
		}
		points, err := c.liveOnMap("", now)
		items, itemErr := c.Store.ItemsByNativeIDs(ctx, []string{noticeID})
		if err != nil || itemErr != nil || len(points) != 0 || len(items) != 1 || items[0].Live != nil {
			t.Fatalf("lone notice created a live position or changed the notice: %+v, %+v, %v, %v", points, items, err, itemErr)
		}
	})
	conv, senderID := insert(t, "$first-share", first, phone, phone, start, live)
	if points, err := c.liveOnMap("", now); err != nil || len(points) != 0 {
		t.Fatalf("a start-only share appears live: %+v, %v", points, err)
	}
	// A duplicate alias cannot make the same message ambiguous.
	update.SenderIDs = append(update.SenderIDs, ghosts[0])
	if !c.applyLiveEvent(update) {
		t.Fatal("a broadcast point was not applied to the original share")
	}
	pid, _, _, err := c.Store.PersonOfIdentity(ctx, senderID)
	if err != nil || pid == 0 {
		t.Fatalf("sender contact = %d, %v", pid, err)
	}
	positions, err := c.liveOnMap("", now)
	if err != nil || len(positions) != 1 || positions[0].PersonID != pid || positions[0].ConversationID != conv ||
		positions[0].NativeID != "$first-share" || positions[0].Lat != update.Lat || positions[0].Lng != update.Lng ||
		positions[0].UpdatedTS != now.UnixMilli() || positions[0].UntilTS != start.Add(liveMaxDuration).UnixMilli() {
		t.Fatalf("live map positions: %+v, %v", positions, err)
	}
	profile, err := c.Store.CreateProfile(ctx, "Fixture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if hidden, err := c.liveOnMap(profile.ID, now); err != nil || len(hidden) != 0 {
		t.Fatalf("position outside its profile: %+v, %v", hidden, err)
	}
	if err = c.Store.SetAccountMember(ctx, profile.ID, localmx.AccountID("whatsapp", first), true); err != nil {
		t.Fatal(err)
	}
	if visible, err := c.liveOnMap(profile.ID, now); err != nil || len(visible) != 1 || visible[0].ConversationID != conv {
		t.Fatalf("position inside its profile: %+v, %v", visible, err)
	}

	for _, tc := range []struct {
		name  string
		stamp time.Time
	}{
		{"newer", start.Add(time.Second)},
		{"older", start.Add(-time.Second)},
	} {
		t.Run(tc.name+" competing notice", func(t *testing.T) {
			noticeID := "$notice-" + tc.name
			insert(t, noticeID, first, group, lid, tc.stamp, notice)
			t.Cleanup(func() {
				if err := c.Store.DeleteItemForMe(ctx, noticeID); err != nil {
					t.Fatal(err)
				}
			})
			other := update
			other.Updated, other.Lat = now.Add(time.Second), 48.3
			if found, settled := c.whatsAppLiveStartOf(other); found != "" || !settled {
				t.Fatalf("a location and notice select a share: %q, %t", found, settled)
			}
			_ = c.applyLiveEvent(other)
			if points, err := c.liveOnMap("", other.Updated); err != nil || len(points) != 1 || points[0].Lat != update.Lat {
				t.Fatalf("a competing notice allowed a point into the direct chat: %+v, %v", points, err)
			}
		})
	}
	insert(t, "$competing-share", first, group, lid, start, live)
	update.Updated, update.Lat = now.Add(time.Second), 48.3
	if found, settled := c.whatsAppLiveStartOf(update); found != "" || !settled {
		t.Fatalf("two shares from a PN and LID select a target: %q, %t", found, settled)
	}
	_ = c.applyLiveEvent(update)
	positions, err = c.liveOnMap("", now.Add(time.Second))
	if err != nil || len(positions) != 1 || positions[0].Lat != 48.2 {
		t.Fatalf("an ambiguous point changed the map: %+v, %v", positions, err)
	}
	// A final received position cannot extend the original share beyond eight hours.
	if _, err = c.Store.SetLiveLocation(ctx, "$first-share", store.LiveLocation{Lat: 48.4, Lng: 17.3,
		UpdatedTS: start.Add(liveMaxDuration - time.Minute).UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	if expired, err := c.liveOnMap("", start.Add(liveMaxDuration)); err != nil || len(expired) != 0 {
		t.Fatalf("an expired position remains on the map: %+v, %v", expired, err)
	}
	items, err := c.Store.ItemsByNativeIDs(ctx, []string{"$first-share"})
	if err != nil || len(items) != 1 || items[0].Live == nil || !items[0].Live.Follows || items[0].Live.Lat != 48.4 || items[0].Live.UntilTS != 0 {
		t.Fatalf("expiry did not preserve the original chat's last reported point: %+v, %v", items, err)
	}
	if _, err := c.Store.InsertItem(ctx, &store.Item{AccountID: localmx.AccountID("whatsapp", first), ConversationID: conv,
		Kind: "message", NativeID: "$revoke", EventType: "m.room.redaction", RelatesTo: "$first-share", RelationType: "redaction", TS: now.UnixMilli()}, false); err != nil {
		t.Fatal(err)
	}
	if revoked, err := c.liveOnMap("", now); err != nil || len(revoked) != 0 {
		t.Fatalf("a revoked position remains on the map: %+v, %v", revoked, err)
	}
}
