//go:build goolm

package matrix

import (
	"context"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/id"
)

// A room keeps one beacon_info per user, so a late stop of a share that a newer one replaced must
// not end the newer one (location-sharing.md "Matrix"). Fictional rooms only.
func TestStopLiveOfAReplacedShareKeepsTheNewerOne(t *testing.T) {
	ctx := context.Background()
	e := startEnv(t)
	f := e.fake
	f.addRoom(liveRoom, []string{me, alice},
		map[string]any{"type": "m.room.name", "state_key": "", "sender": alice, "content": map[string]any{"name": "Walk"}})
	f.addToken(me, "OTHER", password)
	if done, err := passwordLogin(t, e, "me", password); err != nil || done.Type != bridgev2.LoginStepTypeComplete {
		t.Fatalf("login: %+v %v", done, err)
	}
	c := e.br.GetCachedUserLoginByID(LoginID(me)).Client.(*MatrixClient)
	key := networkid.PortalKey{ID: liveRoom, Receiver: LoginID(me)}
	now := time.Now().UnixMilli()
	share := func(infoID id.EventID, sender id.UserID, start int64) {
		c.beacons.put(infoID, &beacon{key: key, sender: sender, start: start, until: start + 3_600_000})
	}
	share("$earlier", me, now-60_000)
	share("$later", me, now-30_000)
	share("$alices", alice, now) // another person's share replaces nothing of the user's

	if err := c.StopLive(ctx, key, "$earlier"); err != nil {
		t.Fatalf("stopping the replaced share: %v", err)
	}
	if n := len(f.sentOfType(beaconInfoUnstable)); n != 0 {
		t.Fatalf("the replaced share's stop sent %d beacon_info events", n)
	}
	if err := c.StopLive(ctx, key, "$later"); err != nil {
		t.Fatalf("stopping the running share: %v", err)
	}
	infos := f.sentOfType(beaconInfoUnstable)
	if len(infos) != 1 || infos[0]["state_key"] != me || infos[0]["content"].(map[string]any)["live"] != false {
		t.Fatalf("the running share's stop = %+v", infos)
	}
}
