package store

import (
	"reflect"
	"testing"
)

func TestMessageExpiryLegacyRestartAndReplay(t *testing.T) {
	ctx := t.Context()
	s := openTestAt(t, 69)
	account := "signal:expiry-fixture"
	room := deviceSyncChat(t, s, account, "signal", "!expiry-fixture:mux.local", "Alice")
	put := func(id, body string, ts int64, state, relation, target string) *Item {
		t.Helper()
		it := &Item{AccountID: account, ConversationID: room, NativeID: id, Kind: "message", EventType: "m.room.message",
			TS: ts, Summary: body, SendStatus: state, RelationType: relation, RelatesTo: target}
		insertSearchItem(t, s, it)
		return it
	}
	put("$old", "basalt", 50, "", "", "")
	for range 2 {
		if err := s.Upgrade(ctx); err != nil {
			t.Fatal(err)
		}
	}
	conv, err := s.GetConversation(ctx, room)
	if err != nil || conv == nil {
		t.Fatalf("conversation: %+v, %v", conv, err)
	}
	if policy, err := s.MessageExpiry(ctx, conv); err != nil || policy.DurationMS != 0 {
		t.Fatalf("default policy: %+v, %v", policy, err)
	}
	policy, err := s.SetMessageExpiry(ctx, conv, GlobalProfile, 3600000)
	if err != nil || policy.DurationMS != 3600000 || policy.EffectiveSinceMS == 0 {
		t.Fatalf("enabled policy: %+v, %v", policy, err)
	}

	replayedOld := put("$old-late", "walnut", policy.EffectiveSinceMS-1, "", "", "")
	base := put("$new", "orchard", policy.EffectiveSinceMS+1, "", "", "")
	edit := put("$edit", "harbor", base.TS+1, "", "edit", base.NativeID)
	accepted := put("$accepted", "lantern", base.TS+2, "pending", "", "")
	held := put("$held", "marble", base.TS+3, "pending", "", "")
	if _, err := s.DB.ExecContext(ctx, `UPDATE most_item SET send_status = 'sent' WHERE id = ?`, accepted.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutItemText(ctx, &ItemText{ItemID: base.ID, Kind: "transcript", Text: "compass"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO most_analyzer_ref
		(profile_id,item_id,conversation_id,fingerprint,first_ts,last_ts) VALUES (?,?,?,?,?,?)`,
		GlobalProfile, base.ID, room, "sample", 1, 1); err != nil {
		t.Fatal(err)
	}
	assertSearchIndexHits(t, s, "harbor", 1)
	assertSearchIndexHits(t, s, "compass", 1)
	var due int64
	if err = s.DB.QueryRowContext(ctx, `SELECT MAX(expires_ms) FROM most_message_expiry`).Scan(&due); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetMessageExpiry(ctx, conv, GlobalProfile, 0); err != nil {
		t.Fatal(err)
	}
	later := put("$later", "maple", base.TS+4, "", "", "")

	reopened := New(s.DB)
	if err = reopened.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	changed, more, err := reopened.ExpireDueMessages(ctx, due)
	if err != nil || more || !reflect.DeepEqual(changed, []int64{room}) {
		t.Fatalf("expiry: %v, %t, %v", changed, more, err)
	}
	for _, id := range []string{base.NativeID, edit.NativeID, accepted.NativeID} {
		if item, err := reopened.ItemByNativeID(ctx, id); err != nil || item != nil {
			t.Fatalf("expired item %q retained: %+v, %v", id, item, err)
		}
	}
	for _, id := range []string{"$old", replayedOld.NativeID, held.NativeID, later.NativeID} {
		if item, err := reopened.ItemByNativeID(ctx, id); err != nil || item == nil {
			t.Fatalf("unexpired item %q lost: %+v, %v", id, item, err)
		}
	}
	for _, it := range []*Item{
		base, edit,
		{AccountID: account, ConversationID: room, Kind: "message", NativeID: "$late-edit", TS: due,
			RelationType: "edit", RelatesTo: base.NativeID, Summary: "replayed"},
	} {
		if inserted, err := reopened.InsertHistoricalItem(ctx, it); err != nil || inserted {
			t.Fatalf("replay %q accepted: %t, %v", it.NativeID, inserted, err)
		}
	}
	assertSearchIndexHits(t, reopened, "harbor", 0)
	assertSearchIndexHits(t, reopened, "compass", 0)
	var retained int
	if err := reopened.DB.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM most_item_text WHERE item_native_id = ?) +
		(SELECT COUNT(*) FROM most_analyzer_ref WHERE item_id = ?)`, base.NativeID, base.ID).Scan(&retained); err != nil || retained != 0 {
		t.Fatalf("derived text or Analyzer work retained: %d, %v", retained, err)
	}
}

func TestMessageExpiryExportsSourceRemoval(t *testing.T) {
	ctx := t.Context()
	from, to := openTest(t), openTest(t)
	account := "imessage:expiry-owner"
	room := deviceSyncChat(t, from, account, "imessage", "imessage/expiry-owner", "Alice")
	conv, err := from.GetConversation(ctx, room)
	if err != nil || conv == nil {
		t.Fatalf("conversation: %+v, %v", conv, err)
	}
	policy, err := from.SetMessageExpiry(ctx, conv, GlobalProfile, 3600000)
	if err != nil {
		t.Fatal(err)
	}
	deviceSyncMessage(t, from, account, room, "expiring", "orchard", policy.EffectiveSinceMS+1, "", "")
	first := deviceSyncPull(t, from, to, "expiry-peer", 10)
	if len(first.Changes) != 1 || first.Changes[0].Removed {
		t.Fatalf("initial projection: %+v", first)
	}
	if changed, _, err := from.ExpireDueMessages(ctx, policy.EffectiveSinceMS+7200000); err != nil || len(changed) != 1 {
		t.Fatalf("expiry: %v, %v", changed, err)
	}
	delta := deviceSyncPull(t, from, to, "expiry-peer", 10)
	if len(delta.Changes) != 1 || !delta.Changes[0].Removed || delta.Changes[0].Body != "" {
		t.Fatalf("removal projection: %+v", delta)
	}
	assertSearchIndexHits(t, to, "orchard", 0)
}
