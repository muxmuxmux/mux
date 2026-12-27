//go:build goolm

package matrix

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"maunium.net/go/mautrix/event"

	"most/core/store"
)

// TestNullEventsAreSkipped feeds a sync and a page of history that hold null in place of an event:
// the nulls are left out and the messages beside them arrive.
func TestNullEventsAreSkipped(t *testing.T) {
	ctx := context.Background()
	e, s, dm, _ := startExtras(t)
	nulls := map[string]any{"events": []any{nil}}
	s.sync(map[string]any{
		"to_device": nulls, "account_data": nulls, "presence": nulls,
		"rooms": map[string]any{"join": map[string]any{dmRoom: map[string]any{
			"state": nulls, "ephemeral": nulls, "account_data": nulls,
			"timeline": map[string]any{"events": []any{nil, s.ev("m.room.message", alice, map[string]any{"msgtype": "m.text", "body": "beside a null"})}},
		}}},
	})
	e.item(t, dm.ID, "the message beside a null", func(it *store.Item) bool { return it.Summary == "beside a null" })

	var page []*event.Event
	if err := json.Unmarshal(mustJSON(t, []any{nil, s.ev("m.room.message", alice, map[string]any{"msgtype": "m.text", "body": "older"}), nil}), &page); err != nil {
		t.Fatal(err)
	}
	portal, err := e.br.GetExistingPortalByKey(ctx, s.c.portalKey(dmRoom))
	if err != nil || portal == nil {
		t.Fatal("no DM portal", err)
	}
	if got := s.c.backfillMessages(ctx, portal, dmRoom, page, time.Time{}); len(got) != 1 {
		t.Fatalf("backfilled %d messages from a page with nulls, want 1", len(got))
	}
}
