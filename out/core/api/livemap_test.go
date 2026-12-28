package api

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"most/core/people"
	"most/core/store"
)

// A followed live location from Alice shows on the Map while it moves, once per person, and
// leaves it when stopped; a start-only one (WhatsApp) and the user's own never show. Fictional
// people and points only.
func TestLiveOnMap(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := context.Background()
	s := c.Store
	_ = s.UpsertAccount(ctx, &store.Account{ID: "telegram:1", Kind: "chat", Network: "telegram"})
	conv, _, _ := s.EnsureConversation(ctx, "!alice:most.local", "telegram:1", "dm")
	alice, _, err := s.EnsureIdentity(ctx, "telegram", "101", "@telegram_101:most.local")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = people.Resolve(ctx, s, alice); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	insert := func(native, payload string, fromMe bool, ts time.Time) {
		t.Helper()
		if _, err := s.InsertItem(ctx, &store.Item{AccountID: "telegram:1", ConversationID: conv, Kind: "message", NativeID: native,
			EventType: "m.room.message", SenderIdentityID: &alice, FromMe: fromMe, TS: ts.UnixMilli(),
			Summary: "Live location", Payload: json.RawMessage(payload)}, false); err != nil {
			t.Fatal(err)
		}
	}
	tg := `{"msgtype":"m.location","body":"Live Location","geo_uri":"geo:48.144,17.1078","org.matrix.msc3488.location":{"description":"Live Location (see your Telegram client for live updates)"}}`
	insert("$a1", tg, false, now.Add(-10*time.Minute))
	insert("$a0", tg, false, now.Add(-8*time.Minute))
	insert("$mine", tg, true, now.Add(-10*time.Minute))
	insert("$wa", `{"msgtype":"m.location","body":"Live location: 48.1, 17.1\n\nLive updates are only visible in the WhatsApp app.","geo_uri":"geo:48.1,17.1"}`, false, now.Add(-10*time.Minute))
	until := now.Add(time.Hour).UnixMilli()
	for _, n := range []string{"$a1", "$a0", "$mine"} {
		updated := now.Add(-time.Minute)
		if n == "$a0" {
			updated = updated.Add(-time.Minute)
		}
		if _, err := s.SetLiveLocation(ctx, n, store.LiveLocation{Lat: 48.145, Lng: 17.109, UpdatedTS: updated.UnixMilli(), UntilTS: until}); err != nil {
			t.Fatal(err)
		}
	}
	var got []LivePosition
	if err = json.Unmarshal(call(t, c, "live.map", map[string]any{}), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].NativeID != "$a1" || got[0].Lat != 48.145 || got[0].UntilTS != until || got[0].ConversationID != conv || got[0].PersonID == 0 {
		t.Fatalf("on the map: %+v", got)
	}
	for _, n := range []string{"$a1", "$a0"} {
		if _, err := s.SetLiveLocation(ctx, n, store.LiveLocation{UpdatedTS: now.UnixMilli(), Stopped: true}); err != nil {
			t.Fatal(err)
		}
	}
	got = nil
	_ = json.Unmarshal(call(t, c, "live.map", map[string]any{}), &got)
	if len(got) != 0 {
		t.Fatalf("a stopped live location stays on the map: %+v", got)
	}
	// After its end time it is off the map too.
	if liveActive(&store.LiveLocation{Follows: true, UntilTS: until}, time.UnixMilli(until)) {
		t.Fatal("active at its end time")
	}
}
