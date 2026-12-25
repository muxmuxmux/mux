//go:build goolm

package matrix

import (
	"context"
	"sync"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"
)

// TestStopLiveAfterRestart stops a share that a previous run of the app left running
// (location-sharing.md "Sending"): the new client knows nothing of it and reads it from the room. A
// share that ran out gets no stop, and somebody else's is never touched. Fictional points only.
func TestStopLiveAfterRestart(t *testing.T) {
	ctx := context.Background()
	e := startEnv(t)
	f := e.fake
	f.addRoom(liveRoom, []string{me, alice},
		map[string]any{"type": "m.room.name", "state_key": "", "sender": alice, "content": map[string]any{"name": "Walk"}})
	f.addToken(me, "OTHER", password)
	if done, err := passwordLogin(t, e, "me", password); err != nil || done.Type != bridgev2.LoginStepTypeComplete {
		t.Fatalf("login: %+v %v", done, err)
	}
	e.conversation(t, liveRoom, "Walk")
	ul := e.br.GetCachedUserLoginByID(LoginID(me))
	c := ul.Client.(*MatrixClient)
	key := networkid.PortalKey{ID: liveRoom, Receiver: LoginID(me)}
	expired, err := c.StartLive(ctx, key, 48.15, 17.11, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	running, err := c.StartLive(ctx, key, 48.15, 17.11, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	a := newPeer(t, f, alice, "ALICEDEV")
	theirs, err := a.cli.SendStateEvent(ctx, liveRoom, event.Type{Type: beaconInfoUnstable, Class: event.StateEventType}, alice,
		map[string]any{"live": true, "timeout": 3_600_000, "org.matrix.msc3488.ts": time.Now().UnixMilli()})
	if err != nil {
		t.Fatal(err)
	}
	c.Disconnect()
	restarted := newClient(e.mc, ul)

	before := len(f.sentOfType(beaconInfoUnstable))
	if err = restarted.StopLive(ctx, key, expired); err != nil {
		t.Fatalf("stopping a share that ran out: %v", err)
	}
	if err = restarted.StopLive(ctx, key, networkid.MessageID(theirs.EventID)); err == nil {
		t.Fatal("another person's share was stopped")
	}
	if n := len(f.sentOfType(beaconInfoUnstable)); n != before {
		t.Fatalf("sent %d stops for shares that need none", n-before)
	}
	if err = restarted.StopLive(ctx, key, running); err != nil {
		t.Fatalf("stopping the share left running: %v", err)
	}
	infos := f.sentOfType(beaconInfoUnstable)
	if len(infos) != before+1 {
		t.Fatalf("sent %d stops, want 1", len(infos)-before)
	}
	last := infos[len(infos)-1]
	content := last["content"].(map[string]any)
	if last["sender"] != me || last["state_key"] != me || content["live"] != false || content["timeout"] != float64(15*60*1000) {
		t.Fatalf("the stop = %+v", last)
	}
}

// A share Alice started before a restart ends when she stops it, though this run has seen nothing of
// it but the stop, which names the event it replaces (location-sharing.md "Matrix").
func TestPeerStopsAShareFromBeforeTheRestart(t *testing.T) {
	e, s, _, _ := startExtras(t)
	var mu sync.Mutex
	var updates []LiveUpdate
	e.mc.OnLive = func(u LiveUpdate) { mu.Lock(); updates = append(updates, u); mu.Unlock() }
	s.c.Disconnect()
	s.c = newClient(e.mc, s.c.login)
	stop := func(replaces string) {
		evt := s.ev(beaconInfoUnstable, alice, map[string]any{"live": false, "timeout": 3_600_000}, alice)
		if replaces != "" {
			evt["unsigned"] = map[string]any{"replaces_state": replaces}
		}
		s.timeline(teamRoom, evt)
	}
	stop("")
	stop("$share")
	mu.Lock()
	defer mu.Unlock()
	if len(updates) != 1 || updates[0].MessageID != "$share" || !updates[0].Stopped {
		t.Fatalf("live updates = %+v, want one stop of $share", updates)
	}
}
