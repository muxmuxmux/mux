//go:build goolm

package matrix

import (
	"testing"

	"most/core/store"
)

// TestGapReadsRoomStateOnce syncs a room after a gap, with a member's profile change in its
// timeline: the catch-up reads the room's full state, and the change does not read it again.
func TestGapReadsRoomStateOnce(t *testing.T) {
	e, s, dm, _ := startExtras(t)
	reads := func() (n int) {
		e.fake.locked(func() { n = e.fake.stateReads })
		return n
	}
	before := reads()
	s.sync(map[string]any{"rooms": map[string]any{"join": map[string]any{dmRoom: map[string]any{"timeline": map[string]any{
		"limited": true, "events": []any{
			s.ev("m.room.member", alice, map[string]any{"membership": "join", "displayname": "alice", "avatar_url": "mxc://" + fakeServer + "/none"}, alice),
		}}}}}})
	// The chat handles its events in order, so by this message every read is done.
	s.timeline(dmRoom, s.ev("m.room.message", alice, map[string]any{"msgtype": "m.text", "body": "after the gap"}))
	e.item(t, dm.ID, "the message after the gap", func(it *store.Item) bool { return it.Summary == "after the gap" })
	if n := reads() - before; n != 1 {
		t.Fatalf("read the room's state %d times, want 1", n)
	}
}
