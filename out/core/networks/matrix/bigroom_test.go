//go:build goolm

package matrix

import (
	"context"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"most/core/localmx"
	"most/core/store"
)

// In a large named group a member change is applied from its event, without reading the room's full
// state for each; a gap, and a state read a day ago, read it again (matrix.md "Conversations").
func TestMemberChangesOfALargeRoomDoNotReadItsState(t *testing.T) {
	old := bigRoomSize
	bigRoomSize = 1
	t.Cleanup(func() { bigRoomSize = old })
	ctx := context.Background()
	e, s, _, team := startExtras(t)
	const dave = "@dave:" + fakeServer
	reads := func() (n int) {
		e.fake.locked(func() { n = e.fake.stateReads })
		return n
	}
	// The chat handles its events in order, so once a message is stored the change before it is applied.
	apply := func(body string, resp map[string]any) int {
		t.Helper()
		before := reads()
		s.sync(resp)
		s.timeline(teamRoom, s.ev("m.room.message", alice, map[string]any{"msgtype": "m.text", "body": body}))
		e.item(t, team.ID, body, func(it *store.Item) bool { return it.Summary == body })
		return reads() - before
	}
	member := func(limited bool, membership string) map[string]any {
		return map[string]any{"rooms": map[string]any{"join": map[string]any{teamRoom: map[string]any{"timeline": map[string]any{
			"limited": limited, "events": []any{s.ev("m.room.member", dave, map[string]any{"membership": membership, "displayname": "Dave"}, dave)}}}}}}
	}
	membership := func() event.Membership {
		t.Helper()
		room := localmx.RoomIDFor("matrix", networkid.PortalKey{ID: teamRoom, Receiver: LoginID(me)})
		m, err := e.br.Matrix.GetMemberInfo(ctx, room, localmx.GhostMXID("matrix", GhostID(id.UserID(dave))))
		if err != nil {
			t.Fatal(err)
		}
		return m.Membership
	}
	s.c.forgetBig(teamRoom)
	if n := apply("first", member(false, "join")); n != 1 {
		t.Fatalf("the first change read the state %d times, want 1", n)
	}
	// Dave is not in the homeserver's state, so only the change itself can add and remove him.
	if n := apply("joined", member(false, "join")); n != 0 || membership() != event.MembershipJoin {
		t.Fatalf("a join read the state %d times and left Dave %q", n, membership())
	}
	if n := apply("left", member(false, "leave")); n != 0 || membership() != event.MembershipLeave {
		t.Fatalf("a leave read the state %d times and left Dave %q", n, membership())
	}
	if n := apply("gap", member(true, "join")); n != 1 {
		t.Fatalf("a gap read the state %d times, want 1", n)
	}
	s.c.membersMu.Lock()
	s.c.big[teamRoom] = time.Now().Add(-bigRoomFor - time.Minute)
	s.c.membersMu.Unlock()
	if n := apply("a day later", member(false, "join")); n != 1 {
		t.Fatalf("a day later the state was read %d times, want 1", n)
	}
	// A room whose name comes from its members is always read in full.
	e.fake.locked(func() { delete(e.fake.rooms[teamRoom].state, "m.room.name|") })
	s.c.forgetBig(teamRoom)
	if n := apply("unnamed", member(false, "join")) + apply("unnamed again", member(false, "leave")); n != 2 {
		t.Fatalf("two changes of an unnamed room read the state %d times, want 2", n)
	}
}
