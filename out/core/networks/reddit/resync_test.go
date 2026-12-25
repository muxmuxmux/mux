package reddit

import (
	"context"
	"testing"
	"time"
)

// TestGapReadsRoomStateOnce syncs a room after a gap, with a member's change in its timeline: the
// catch-up reads the room's full state, and the change does not read it again.
func TestGapReadsRoomStateOnce(t *testing.T) {
	ctx := context.Background()
	e := startEnv(t)
	if _, err := e.login(t, map[string]string{FieldSession: "good", FieldLoid: "l1"}); err != nil {
		t.Fatal(err)
	}
	dm := e.conversation(t, dmRoom, "alice_r")
	has := func(summary string) func() bool {
		return func() bool {
			items, _ := e.st.ListItems(ctx, dm.ID, 0, 10)
			for _, it := range items {
				if it.Summary == summary {
					return true
				}
			}
			return false
		}
	}
	waitFor(t, "the DM's history", has("hi from reddit"))
	e.conversation(t, channelRoom, "r/golang chat") // the channel's state is read too
	var before int
	e.fake.locked(func() {
		before = e.fake.stateReads
		// The chat handles its events in order, so by the message every read is done.
		e.fake.pending = append(e.fake.pending,
			map[string]any{dmRoom: map[string]any{"timeline": map[string]any{"limited": true, "events": []any{member(alice, "alice_r")}}}},
			map[string]any{dmRoom: map[string]any{"timeline": map[string]any{"events": []any{message("$g1", alice, "after the gap", time.Now().UnixMilli(), nil)}}}})
	})
	waitFor(t, "the message after the gap", has("after the gap"))
	e.fake.locked(func() {
		if n := e.fake.stateReads - before; n != 1 {
			t.Fatalf("read the room's state %d times, want 1", n)
		}
	})
}
